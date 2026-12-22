//! Estado do app e as ações da interface.
use std::sync::{Arc, Mutex};

use libwebrtc::peer_connection_factory::PeerConnectionFactory;
use serde::Serialize;
use serde_json::{Value, json};
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_store::StoreExt;
use tokio::sync::Notify;

use crate::client::Link;
use crate::protocol::{AppLobby, Envelope, normalize_code};
use crate::publisher::Publisher;

const STORE: &str = "telinha.json";
const TOKEN_KEY: &str = "appToken";

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct UiState {
    pub paired: bool,
    pub connected: bool,
    pub lobby: Option<AppLobby>,
    /// "idle" | "starting" | "live"
    pub streaming: String,
    pub source: Option<String>,
    pub viewers: u32,
    pub idle_warning: Option<u32>,
    pub error: Option<String>,
    pub api_url: String,
}

pub struct Controller {
    pub app: AppHandle,
    pub api: String,
    pub token_changed: Notify,
    autostart: Option<String>,
    token: Mutex<Option<String>>,
    state: Mutex<UiState>,
    link: Mutex<Option<Arc<Link>>>,
    publisher: tokio::sync::Mutex<Option<Publisher>>,
    factory: PeerConnectionFactory,
}

pub fn show_window(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

fn ended_message(reason: &str) -> Option<String> {
    let m = match reason {
        "idle" => "A transmissão parou: ninguém assistiu por 5 minutos.",
        "budget_locked" => "A cota de transmissão do mês acabou.",
        "ended_by_owner" => "O dono da sala encerrou sua transmissão.",
        "permission_revoked" => "Você perdeu a permissão de transmitir nesta sala.",
        "failed" => "A transmissão falhou. Tente de novo.",
        "replaced" => "A sala foi aberta de novo no navegador. Comece a transmissão outra vez.",
        "kicked" | "banned" | "deleted" => "Você saiu da sala.",
        _ => return None,
    };
    Some(m.to_string())
}

impl Controller {
    pub fn new(app: AppHandle, api: String, autostart: Option<String>) -> Arc<Self> {
        let token = app
            .store(STORE)
            .ok()
            .and_then(|s| s.get(TOKEN_KEY))
            .and_then(|v| v.as_str().map(str::to_string));
        let state = UiState { paired: token.is_some(), streaming: "idle".into(), api_url: api.clone(), ..Default::default() };
        Arc::new(Self {
            app,
            api,
            token_changed: Notify::new(),
            autostart,
            token: Mutex::new(token),
            state: Mutex::new(state),
            link: Mutex::new(None),
            publisher: tokio::sync::Mutex::new(None),
            factory: PeerConnectionFactory::default(),
        })
    }

    pub fn snapshot(&self) -> UiState {
        self.state.lock().unwrap().clone()
    }

    fn update(&self, f: impl FnOnce(&mut UiState)) {
        let s = {
            let mut st = self.state.lock().unwrap();
            f(&mut st);
            st.clone()
        };
        let _ = self.app.emit("state", s);
    }

    pub fn token(&self) -> Option<String> {
        self.token.lock().unwrap().clone()
    }

    fn save_token(&self, tok: Option<&str>) {
        if let Ok(store) = self.app.store(STORE) {
            match tok {
                Some(t) => store.set(TOKEN_KEY, json!(t)),
                None => {
                    store.delete(TOKEN_KEY);
                }
            }
            let _ = store.save();
        }
        *self.token.lock().unwrap() = tok.map(str::to_string);
        self.update(|s| s.paired = tok.is_some());
        self.token_changed.notify_waiters();
        self.token_changed.notify_one();
    }

    pub fn forget_token(&self) {
        self.save_token(None);
        if let Some(l) = self.link.lock().unwrap().take() {
            l.send(Envelope::new("bye", Value::Null)); // a conexão cai ao trocar o token
        }
    }

    /// Troca o código de pareamento por uma credencial.
    pub async fn pair(self: &Arc<Self>, raw: &str) -> Result<(), String> {
        let code = normalize_code(raw);
        if code.len() != 9 {
            return Err("O código tem 8 letras e números, como K7QM-4TX2.".into());
        }
        let res = reqwest::Client::new()
            .post(format!("{}/api/app/pair", self.api.trim_end_matches('/')))
            .json(&json!({ "code": code }))
            .send()
            .await
            .map_err(|_| "Não foi possível falar com o servidor do Telinha.".to_string())?;
        match res.status().as_u16() {
            201 => {}
            400 => return Err("Código inválido ou expirado. Gere outro no site.".into()),
            429 => return Err("Muitas tentativas. Espere um minuto.".into()),
            _ => return Err("O servidor recusou o pareamento. Tente de novo.".into()),
        }
        let body: Value = res.json().await.map_err(|_| "Resposta inválida do servidor.".to_string())?;
        let tok = body.get("token").and_then(|t| t.as_str()).ok_or("Resposta inválida do servidor.")?;
        self.update(|s| s.error = None);
        self.save_token(Some(tok));
        Ok(())
    }

    pub async fn on_connected(self: &Arc<Self>, link: Arc<Link>) {
        *self.link.lock().unwrap() = Some(link);
        self.update(|s| {
            s.connected = true;
            s.error = None;
        });
    }

    pub async fn on_disconnected(self: &Arc<Self>, err: Option<String>) {
        self.link.lock().unwrap().take();
        if let Some(p) = self.publisher.lock().await.take() {
            p.close();
        }
        self.update(|s| {
            s.connected = false;
            s.lobby = None;
            s.streaming = "idle".into();
            s.viewers = 0;
            s.idle_warning = None;
            if err.is_some() {
                s.error = err;
            }
        });
    }

    pub async fn on_lobby(self: &Arc<Self>, lobby: Option<AppLobby>) {
        if lobby.is_none() {
            if let Some(p) = self.publisher.lock().await.take() {
                p.close();
            }
            self.update(|s| {
                s.streaming = "idle".into();
                s.viewers = 0;
                s.idle_warning = None;
            });
        }
        self.update(|s| s.lobby = lobby);
    }

    pub async fn on_stream_request(self: &Arc<Self>, _lobby_code: String) {
        show_window(&self.app);
        let _ = self.app.emit("stream-request", ());
        if let Some(src) = self.autostart.clone() {
            if self.snapshot().streaming == "idle" {
                let me = self.clone();
                tauri::async_runtime::spawn(async move {
                    if let Err(e) = me.start_stream(src).await {
                        log::warn!("autostart: {e}");
                    }
                });
            }
        }
    }

    pub fn on_viewers(&self, n: u32) {
        self.update(|s| {
            s.viewers = n;
            if n > 0 {
                s.idle_warning = None;
            }
        });
    }

    pub fn on_idle_warning(&self, secs: u32) {
        self.update(|s| s.idle_warning = Some(secs));
    }

    pub async fn on_stream_ended(self: &Arc<Self>, reason: &str) {
        if let Some(p) = self.publisher.lock().await.take() {
            p.close();
        }
        let msg = ended_message(reason);
        self.update(|s| {
            s.streaming = "idle".into();
            s.viewers = 0;
            s.idle_warning = None;
            if msg.is_some() {
                s.error = msg;
            }
        });
    }

    pub async fn on_error(self: &Arc<Self>, msg: String) {
        self.update(|s| s.error = Some(msg));
    }

    /// Começa a transmitir a fonte na sala em que o navegador está.
    pub async fn start_stream(self: &Arc<Self>, source_id: String) -> Result<(), String> {
        let link = self.link.lock().unwrap().clone().ok_or("Sem conexão com o servidor.")?;
        {
            let st = self.snapshot();
            let lobby = st.lobby.ok_or("Entre numa sala pelo navegador.")?;
            if !lobby.can_share {
                return Err("Você não tem permissão para transmitir nesta sala.".into());
            }
            if st.streaming != "idle" {
                return Err("Você já está transmitindo.".into());
            }
        }
        let mut slot = self.publisher.lock().await;
        self.update(|s| {
            s.streaming = "starting".into();
            s.source = Some(source_id.clone());
            s.error = None;
        });
        match Publisher::start(&self.factory, &link, &source_id).await {
            Ok(p) => {
                if self.snapshot().streaming != "starting" {
                    p.close(); // acabou enquanto conectava
                    link.send(Envelope::new("stream_stop", Value::Null));
                    return Err("A transmissão foi encerrada.".into());
                }
                *slot = Some(p);
                self.update(|s| {
                    s.streaming = "live".into();
                    s.viewers = 0;
                    s.idle_warning = None;
                });
                Ok(())
            }
            Err(e) => {
                link.send(Envelope::new("stream_stop", Value::Null));
                let msg = format!("Não foi possível transmitir: {e}");
                self.update(|s| {
                    s.streaming = "idle".into();
                    s.error = Some(msg.clone());
                });
                Err(msg)
            }
        }
    }

    pub async fn stop_stream(self: &Arc<Self>) {
        if let Some(p) = self.publisher.lock().await.take() {
            p.close();
        }
        if let Some(l) = self.link.lock().unwrap().clone() {
            l.send(Envelope::new("stream_stop", Value::Null));
        }
        self.update(|s| {
            s.streaming = "idle".into();
            s.viewers = 0;
            s.idle_warning = None;
        });
    }
}
