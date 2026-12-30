//! Estado do app e as ações da interface.
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use libwebrtc::peer_connection_factory::PeerConnectionFactory;
use libwebrtc::video_source::VideoResolution;
use libwebrtc::video_source::native::NativeVideoSource;
use serde::Serialize;
use serde_json::{Value, json};
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_store::StoreExt;
use tokio::sync::Notify;

use crate::audio::{self, AudioChoice};
use crate::client::Link;
use crate::mode::ContentMode;
use crate::protocol::{AppLobby, Envelope, LowLayer, PROTOCOL_VERSION, normalize_code};
use crate::capture;
use crate::publisher::{self, Publisher};
use crate::version;

const STORE: &str = "telinha.json";
const TOKEN_KEY: &str = "appToken";
const EXCLUDE_KEY: &str = "audioExclude";
const MODE_KEY: &str = "contentMode";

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
    /// Aviso que não impede a transmissão (ex.: sem áudio).
    pub warning: Option<String>,
    /// Versão do app ("dev" em builds locais).
    pub app_version: String,
    /// Versão do app na última release, segundo o backend.
    pub latest_app: Option<String>,
    /// O protocolo do backend é diferente do deste app.
    pub protocol_mismatch: bool,
    /// Camada 360p ligada agora.
    pub low_layer: bool,
    /// "motion" (filme, jogo) ou "text" (código, slides).
    pub content_mode: ContentMode,
}

pub struct Controller {
    pub app: AppHandle,
    pub api: String,
    /// Versão do app ("dev" em builds locais).
    pub app_version: String,
    pub token_changed: Notify,
    autostart: Option<String>,
    token: Mutex<Option<String>>,
    state: Mutex<UiState>,
    link: Mutex<Option<Arc<Link>>>,
    /// Só guarda a transmissão pronta: nunca fica travado durante a negociação.
    /// Canal da prévia ao vivo da janela (vale para qualquer transmissão).
    pub live_preview: Arc<crate::preview::LiveSink>,
    publisher: Mutex<Option<Publisher>>,
    /// Muda a cada início/fim: um início que terminar depois de um fim é descartado.
    generation: AtomicU64,
    /// Sala pedida pelo navegador no último stream_request.
    target_lobby: Mutex<Option<String>>,
    /// Código de um link telinha:// esperando confirmação (já pareado).
    pending_pair: Mutex<Option<String>>,
    /// Último pedido do servidor para a camada 360p (pode chegar antes de a
    /// transmissão ficar guardada em `publisher`).
    low_wanted: AtomicBool,
    factory: PeerConnectionFactory,
}

pub fn show_window(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

fn source_gone_message(window: bool) -> &'static str {
    if window {
        "A janela que você transmitia foi fechada. A transmissão foi encerrada."
    } else {
        "A tela que você transmitia não está mais disponível. A transmissão foi encerrada."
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
        let app_version = version::display_version(&app.package_info().version.to_string(), cfg!(debug_assertions));
        let content_mode = app
            .store(STORE)
            .ok()
            .and_then(|s| s.get(MODE_KEY))
            .and_then(|v| serde_json::from_value::<ContentMode>(v).ok())
            .unwrap_or_default();
        let state = UiState {
            paired: token.is_some(),
            content_mode,
            streaming: "idle".into(),
            app_version: app_version.clone(),
            ..Default::default()
        };
        Arc::new(Self {
            app,
            api,
            app_version,
            token_changed: Notify::new(),
            autostart,
            token: Mutex::new(token),
            state: Mutex::new(state),
            link: Mutex::new(None),
            live_preview: Arc::new(std::sync::Mutex::new(None)),
            publisher: Mutex::new(None),
            generation: AtomicU64::new(0),
            target_lobby: Mutex::new(None),
            pending_pair: Mutex::new(None),
            low_wanted: AtomicBool::new(false),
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

    /// Apps de voz excluídos do áudio do "sistema" (editável nas configurações).
    pub fn audio_exclude(&self) -> Vec<String> {
        self.app
            .store(STORE)
            .ok()
            .and_then(|s| s.get(EXCLUDE_KEY))
            .and_then(|v| serde_json::from_value::<Vec<String>>(v).ok())
            .unwrap_or_else(|| audio::DEFAULT_EXCLUDE.iter().map(|s| s.to_string()).collect())
    }

    pub fn set_audio_exclude(&self, list: Vec<String>) {
        let list: Vec<String> = list.into_iter().map(|s| s.trim().to_string()).filter(|s| !s.is_empty()).collect();
        if let Ok(store) = self.app.store(STORE) {
            store.set(EXCLUDE_KEY, json!(list));
            let _ = store.save();
        }
    }

    /// Guarda o modo de conteúdo e, transmitindo, troca na hora (sem parar). O modo
    /// só é salvo e mostrado depois que a troca deu certo.
    pub async fn set_content_mode(self: &Arc<Self>, mode: ContentMode) -> Result<(), String> {
        let st = self.snapshot();
        if st.content_mode == mode {
            return Ok(());
        }
        match st.streaming.as_str() {
            "starting" => return Err("Espere a transmissão começar para trocar o modo.".into()),
            "live" => self.switch_mode(mode, st.source).await?,
            _ => {}
        }
        if let Ok(store) = self.app.store(STORE) {
            store.set(MODE_KEY, json!(mode));
            let _ = store.save();
        }
        self.update(|s| s.content_mode = mode);
        Ok(())
    }

    /// Troca a fonte de vídeo pela do modo novo e reinicia a captura nela.
    async fn switch_mode(self: &Arc<Self>, mode: ContentMode, source: Option<String>) -> Result<(), String> {
        let source_id = source.ok_or("Não há transmissão ao vivo.")?;
        let my = self.generation.load(Ordering::SeqCst);
        let shared = {
            let slot = self.publisher.lock().unwrap();
            slot.as_ref().ok_or("Não há transmissão ao vivo.")?.video_target().1
        };
        // Captura nova numa fonte de vídeo nova (marcada como tela ou não, conforme o modo).
        let video = NativeVideoSource::new(VideoResolution { width: capture::MAX_W as u32, height: capture::MAX_H as u32 }, mode.params().screencast);
        let v = video.clone();
        let new = tauri::async_runtime::spawn_blocking(move || capture::start(&source_id, v, shared))
            .await
            .map_err(|e| e.to_string())?
            .map_err(|e| format!("Não deu para trocar o modo: {e}"))?;
        let swapped = {
            let mut slot = self.publisher.lock().unwrap();
            match slot.as_mut() {
                Some(p) if self.generation.load(Ordering::SeqCst) == my => match p.set_mode(&self.factory, mode, video) {
                    Ok(_) => Ok(p.swap_capture(new)),
                    Err(e) => Err((new, format!("Não deu para trocar o modo: {e}"))),
                },
                _ => Err((new, "A transmissão foi encerrada.".into())),
            }
        };
        match swapped {
            Ok(mut old) => {
                tauri::async_runtime::spawn_blocking(move || old.stop());
                Ok(())
            }
            Err((mut new, msg)) => {
                tauri::async_runtime::spawn_blocking(move || new.stop());
                Err(msg)
            }
        }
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
        // Confere a versão a cada conexão (e baixa a nova em segundo plano no Windows).
        let app = self.app.clone();
        tauri::async_runtime::spawn(async move { crate::updater::background_check(&app).await });
    }

    /// Consulta GET /api/version e atualiza latestApp/protocolMismatch.
    pub async fn refresh_version(&self) -> anyhow::Result<version::VersionInfo> {
        let info = version::fetch(&self.api).await?;
        let latest = Some(info.latest_app.clone()).filter(|v| !v.is_empty());
        let mismatch = info.protocol != PROTOCOL_VERSION;
        if mismatch {
            log::warn!("protocolo do servidor {} ≠ {PROTOCOL_VERSION} do app", info.protocol);
        }
        self.update(|s| {
            s.latest_app = latest;
            s.protocol_mismatch = mismatch;
        });
        Ok(info)
    }

    /// O servidor pediu para ligar/desligar a camada 360p: aplica e confirma.
    pub fn on_low_layer(&self, enabled: bool) {
        self.low_wanted.store(enabled, Ordering::SeqCst);
        // A trava da transmissão fica com quem aplica até o ack sair: assim o ack
        // daqui e o do start_stream (pedido que chegou enquanto conectava) nunca
        // saem fora de ordem.
        let slot = self.publisher.lock().unwrap();
        let Some(p) = slot.as_ref() else { return }; // ainda conectando: start_stream aplica ao guardar
        let ok = self.send_low_ack(enabled, p.set_low_layer(enabled));
        drop(slot);
        if ok {
            self.update(|s| s.low_layer = enabled);
        }
    }

    /// Confirma ao servidor a camada 360p aplicada (false: não deu para aplicar).
    fn send_low_ack(&self, enabled: bool, applied: anyhow::Result<()>) -> bool {
        if let Err(e) = applied {
            log::warn!("camada 360p: {e}");
            return false;
        }
        if let Some(l) = self.link.lock().unwrap().clone() {
            l.send(Envelope::new("low_layer_ack", json!(LowLayer { enabled })));
        }
        true
    }

    pub async fn on_disconnected(self: &Arc<Self>, err: Option<String>) {
        self.link.lock().unwrap().take();
        self.end_local();
        self.update(|s| {
            s.connected = false;
            s.lobby = None;
            s.streaming = "idle".into();
            s.low_layer = false;
            s.viewers = 0;
            s.idle_warning = None;
            if err.is_some() {
                s.error = err;
            }
        });
    }

    pub async fn on_lobby(self: &Arc<Self>, lobby: Option<AppLobby>) {
        if lobby.is_none() {
            self.end_local();
            self.update(|s| {
                s.streaming = "idle".into();
                s.low_layer = false;
                s.viewers = 0;
                s.idle_warning = None;
            });
        }
        self.update(|s| s.lobby = lobby);
    }

    pub async fn on_stream_request(self: &Arc<Self>, lobby_code: String) {
        *self.target_lobby.lock().unwrap() = Some(lobby_code);
        show_window(&self.app);
        let _ = self.app.emit("stream-request", ());
        if let Some(src) = self.autostart.clone() {
            if self.snapshot().streaming == "idle" {
                let me = self.clone();
                tauri::async_runtime::spawn(async move {
                    if let Err(e) = me.start_stream(src, AudioChoice::Auto).await {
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
        self.end_local();
        let msg = ended_message(reason);
        self.update(|s| {
            s.streaming = "idle".into();
            s.low_layer = false;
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

    /// Encerra a transmissão local (captura e conexão) e invalida inícios em andamento.
    fn end_local(&self) {
        self.generation.fetch_add(1, Ordering::SeqCst);
        if let Some(p) = self.publisher.lock().unwrap().take() {
            p.close();
        }
    }

    /// Começa a transmitir a fonte na sala pedida pelo navegador.
    pub async fn start_stream(self: &Arc<Self>, source_id: String, audio_choice: AudioChoice) -> Result<(), String> {
        let link = self.link.lock().unwrap().clone().ok_or("Sem conexão com o servidor.")?;
        let st = self.snapshot();
        let lobby = st.lobby.ok_or("Entre numa sala pelo navegador.")?;
        if !lobby.can_share {
            return Err("Você não tem permissão para transmitir nesta sala.".into());
        }
        if let Some(other) = &lobby.busy_by {
            return Err(format!("{other} já está transmitindo."));
        }
        if st.streaming != "idle" {
            return Err("Você já está transmitindo.".into());
        }
        let code = self.target_lobby.lock().unwrap().take().unwrap_or(lobby.code);
        let my = self.generation.fetch_add(1, Ordering::SeqCst) + 1;
        self.low_wanted.store(false, Ordering::SeqCst);
        self.update(|s| {
            s.streaming = "starting".into();
            s.source = Some(source_id.clone());
            s.error = None;
            s.warning = None;
        });
        let exclude = self.audio_exclude();
        let src = source_id.clone();
        let plan = tauri::async_runtime::spawn_blocking(move || audio::plan(&audio_choice, &src, &exclude, audio::window_app))
            .await
            .unwrap_or(audio::Plan::None);
        let me = self.clone();
        let on_fail = move || {
            tauri::async_runtime::spawn(async move { me.on_video_failed(my).await });
        };
        let me = self.clone();
        let on_source_gone = move || {
            tauri::async_runtime::spawn(async move { me.on_source_gone(my).await });
        };
        let mode = self.snapshot().content_mode;
        match Publisher::start(&self.app, &self.factory, &link, &source_id, plan, &code, mode, self.live_preview.clone(), on_fail, on_source_gone)
            .await
        {
            Ok(p) => {
                let warning = p.audio_warning.clone();
                let mut slot = self.publisher.lock().unwrap();
                if self.generation.load(Ordering::SeqCst) != my {
                    p.close(); // acabou enquanto conectava
                    link.send(Envelope::new("stream_stop", Value::Null));
                    return Err("A transmissão foi encerrada.".into());
                }
                // low_layer que chegou enquanto conectava (o ack sai ainda com a trava).
                if self.low_wanted.load(Ordering::SeqCst) {
                    let applied = p.set_low_layer(true);
                    self.send_low_ack(true, applied);
                }
                let low_layer = p.low_layer();
                *slot = Some(p);
                drop(slot);
                self.update(|s| {
                    s.streaming = "live".into();
                    s.low_layer = low_layer;
                    s.viewers = 0;
                    s.idle_warning = None;
                    s.warning = warning;
                });
                Ok(())
            }
            Err(e) => {
                let msg = format!("Não foi possível transmitir: {e}");
                if self.generation.load(Ordering::SeqCst) == my {
                    link.send(Envelope::new("stream_stop", Value::Null));
                    self.update(|s| {
                        s.streaming = "idle".into();
                        s.low_layer = false;
                        s.error = Some(msg.clone());
                    });
                }
                Err(msg)
            }
        }
    }

    /// Troca a tela/janela e o áudio no meio da transmissão, sem parar: a
    /// captura nova passa a alimentar as mesmas faixas. Se a tela nova não abrir,
    /// a transmissão continua com a antiga.
    pub async fn switch_source(self: &Arc<Self>, source_id: String, audio_choice: AudioChoice) -> Result<(), String> {
        if self.snapshot().streaming != "live" {
            return Err("Não há transmissão ao vivo para trocar.".into());
        }
        let my = self.generation.load(Ordering::SeqCst);
        let (video, shared, audio_source) = {
            let slot = self.publisher.lock().unwrap();
            let p = slot.as_ref().ok_or("Não há transmissão ao vivo para trocar.")?;
            let (v, sh) = p.video_target();
            (v, sh, p.audio_target())
        };
        let still_mine = |me: &Self| me.generation.load(Ordering::SeqCst) == my;

        // Vídeo: abre a captura nova antes de largar a antiga.
        if self.snapshot().source.as_deref() != Some(source_id.as_str()) {
            let src = source_id.clone();
            let new = tauri::async_runtime::spawn_blocking(move || capture::start(&src, video, shared))
                .await
                .map_err(|e| e.to_string())?
                .map_err(|e| format!("Não deu para trocar a tela: {e}. A transmissão continua com a anterior."))?;
            let old = {
                let mut slot = self.publisher.lock().unwrap();
                match slot.as_mut() {
                    Some(p) if still_mine(self) => Ok(p.swap_capture(new)),
                    _ => Err(new), // acabou enquanto trocava
                }
            };
            let mut stale = old.unwrap_or_else(|new| new);
            tauri::async_runtime::spawn_blocking(move || stale.stop());
            self.update(|s| s.source = Some(source_id.clone()));
        }

        // Áudio: para a captura antiga e começa a do plano novo (o modo
        // "automático" depende da tela escolhida).
        let exclude = self.audio_exclude();
        let src = source_id.clone();
        let plan = tauri::async_runtime::spawn_blocking(move || audio::plan(&audio_choice, &src, &exclude, audio::window_app))
            .await
            .unwrap_or(audio::Plan::None);
        let old_audio = {
            let mut slot = self.publisher.lock().unwrap();
            match slot.as_mut() {
                Some(p) if still_mine(self) => p.swap_audio(None),
                _ => return Ok(()),
            }
        };
        if let Some(mut a) = old_audio {
            let _ = tauri::async_runtime::spawn_blocking(move || a.stop()).await;
        }
        let (cap, warning) = publisher::start_audio(plan, audio_source).await;
        let leftover = {
            let mut slot = self.publisher.lock().unwrap();
            match slot.as_mut() {
                Some(p) if still_mine(self) => p.swap_audio(cap),
                _ => cap,
            }
        };
        if let Some(mut a) = leftover {
            tauri::async_runtime::spawn_blocking(move || a.stop());
        }
        self.update(|s| {
            s.warning = warning;
            s.error = None;
        });
        Ok(())
    }

    async fn on_video_failed(self: &Arc<Self>, my: u64) {
        if self.generation.load(Ordering::SeqCst) == my {
            self.stop_stream().await;
            self.update(|s| s.error = Some("A conexão de vídeo caiu. Transmita de novo.".into()));
        }
    }

    /// A tela ou janela transmitida deixou de existir: encerra (vídeo congelado com o
    /// áudio seguindo não serve para ninguém).
    async fn on_source_gone(self: &Arc<Self>, my: u64) {
        if self.generation.load(Ordering::SeqCst) == my {
            let window = self.snapshot().source.is_some_and(|s| s.starts_with("window:"));
            self.stop_stream().await;
            self.update(|s| s.error = Some(source_gone_message(window).into()));
        }
    }

    pub async fn stop_stream(self: &Arc<Self>) {
        self.end_local();
        if let Some(l) = self.link.lock().unwrap().clone() {
            l.send(Envelope::new("stream_stop", Value::Null));
        }
        self.update(|s| {
            s.streaming = "idle".into();
            s.low_layer = false;
            s.viewers = 0;
            s.idle_warning = None;
        });
    }

    /// Link telinha:// com o app já pareado: pede confirmação na interface.
    pub fn ask_pair(&self, code: String) {
        *self.pending_pair.lock().unwrap() = Some(code.clone());
        show_window(&self.app);
        let _ = self.app.emit("pair-confirm", code);
    }

    pub fn pending_pair(&self) -> Option<String> {
        self.pending_pair.lock().unwrap().clone()
    }

    pub fn take_pending_pair(&self) -> Option<String> {
        self.pending_pair.lock().unwrap().take()
    }
}
