//! Conexão com o backend (/ws/app): pareamento, estado e sinalização.
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use anyhow::{Result, anyhow};
use futures_util::{SinkExt, StreamExt};
use serde_json::{Value, json};
use tokio::sync::{mpsc, oneshot};
use tokio_tungstenite::tungstenite::Message;

use crate::controller::Controller;
use crate::protocol::{self, Envelope};

/// Canal de mensagens de uma conexão aberta, com espera de respostas.
pub struct Link {
    tx: mpsc::UnboundedSender<Envelope>,
    waiters: Mutex<HashMap<&'static str, oneshot::Sender<Result<Value, String>>>>,
}

impl Link {
    pub fn send(&self, env: Envelope) -> bool {
        self.tx.send(env).is_ok()
    }

    /// Envia e espera a resposta do tipo `expect` (ou o erro correspondente).
    pub async fn request(&self, env: Envelope, expect: &'static str) -> Result<Value> {
        let (tx, rx) = oneshot::channel();
        self.waiters.lock().unwrap().insert(expect, tx);
        if !self.send(env) {
            self.waiters.lock().unwrap().remove(expect);
            return Err(anyhow!("a conexão com o servidor caiu"));
        }
        match tokio::time::timeout(Duration::from_secs(25), rx).await {
            Ok(Ok(Ok(v))) => Ok(v),
            Ok(Ok(Err(msg))) => Err(anyhow!(msg)),
            Ok(Err(_)) => Err(anyhow!("a conexão com o servidor caiu")),
            Err(_) => Err(anyhow!("o servidor não respondeu")),
        }
    }

    fn resolve(&self, kind: &str, v: Result<Value, String>) -> bool {
        if let Some(tx) = self.waiters.lock().unwrap().remove(kind) {
            let _ = tx.send(v);
            return true;
        }
        false
    }
}

/// app_hello: credencial, versão do app e do protocolo.
fn hello(token: &str, version: &str) -> Value {
    json!({ "token": token, "version": version, "protocol": protocol::PROTOCOL_VERSION })
}

pub fn ws_url(api: &str) -> String {
    let base = api.trim_end_matches('/');
    let base = if let Some(r) = base.strip_prefix("https://") {
        format!("wss://{r}")
    } else if let Some(r) = base.strip_prefix("http://") {
        format!("ws://{r}")
    } else {
        base.to_string()
    };
    format!("{base}/ws/app")
}

const READ_DEADLINE: Duration = Duration::from_secs(60);

enum Ended {
    Unauthorized,
    Dropped,
}

/// Mantém a conexão aberta enquanto houver pareamento, reconectando com espera crescente.
pub async fn run(ctrl: Arc<Controller>) {
    let mut backoff = Duration::from_secs(1);
    loop {
        let Some(token) = ctrl.token() else {
            ctrl.token_changed.notified().await;
            continue;
        };
        match session(&ctrl, &token).await {
            Ok(Ended::Unauthorized) => {
                log::warn!("credencial recusada: voltando ao pareamento");
                ctrl.forget_token();
                ctrl.on_disconnected(Some("Este app foi despareado. Pareie de novo pelo site.".into())).await;
                continue;
            }
            Ok(Ended::Dropped) => backoff = Duration::from_secs(1),
            Err(e) => log::warn!("conexão: {e:#}"),
        }
        ctrl.on_disconnected(None).await;
        tokio::select! {
            _ = tokio::time::sleep(backoff) => {}
            _ = ctrl.token_changed.notified() => {}
        }
        backoff = (backoff * 2).min(Duration::from_secs(30));
    }
}

async fn session(ctrl: &Arc<Controller>, token: &str) -> Result<Ended> {
    let (ws, _) = tokio::time::timeout(Duration::from_secs(10), tokio_tungstenite::connect_async(ws_url(&ctrl.api))).await??;
    let (mut sink, mut stream) = ws.split();
    let (tx, mut rx) = mpsc::unbounded_channel::<Envelope>();
    let link = Arc::new(Link { tx, waiters: Mutex::new(HashMap::new()) });
    link.send(Envelope::new("app_hello", hello(token, &ctrl.app_version)));
    let writer = tokio::spawn(async move {
        while let Some(env) = rx.recv().await {
            let text = serde_json::to_string(&env).unwrap_or_default();
            if sink.send(Message::text(text)).await.is_err() {
                break;
            }
        }
        let _ = sink.close().await;
    });
    ctrl.on_connected(link.clone()).await;

    let mut result = Ok(Ended::Dropped);
    loop {
        // Credencial trocada (pareou de novo ou despareou): reconecta com a nova.
        // O servidor pinga a cada 25 s: 60 s sem nada é queda silenciosa
        // (Wi-Fi caiu, o Mac dormiu) e a conexão é refeita.
        let msg = tokio::select! {
            m = stream.next() => m,
            _ = tokio::time::sleep(READ_DEADLINE) => {
                log::warn!("sem notícias do servidor há {READ_DEADLINE:?}: reconectando");
                break;
            }
            _ = ctrl.token_changed.notified() => {
                if ctrl.token().as_deref() == Some(token) { continue; }
                break;
            }
        };
        let Some(msg) = msg else { break };
        let msg = match msg {
            Ok(m) => m,
            Err(e) => {
                result = Err(e.into());
                break;
            }
        };
        match msg {
            Message::Text(t) => {
                let Ok(env) = serde_json::from_str::<Envelope>(&t) else { continue };
                if handle(ctrl, &link, env).await {
                    result = Ok(Ended::Unauthorized);
                    break;
                }
            }
            Message::Close(Some(f)) if u16::from(f.code) == 4003 => {
                result = Ok(Ended::Unauthorized);
                break;
            }
            Message::Close(_) => break,
            _ => {}
        }
    }
    writer.abort();
    // Quem esperava resposta desiste.
    for (_, tx) in link.waiters.lock().unwrap().drain() {
        let _ = tx.send(Err("a conexão com o servidor caiu".into()));
    }
    result
}

/// Trata uma mensagem do servidor. Devolve true se o app foi despareado.
async fn handle(ctrl: &Arc<Controller>, link: &Link, env: Envelope) -> bool {
    match env.kind.as_str() {
        "app_state" => {
            let Ok(s) = serde_json::from_value::<protocol::AppState>(env.payload) else { return false };
            if !s.paired {
                return true;
            }
            ctrl.on_lobby(s.lobby).await;
        }
        "stream_request" => {
            if let Ok(r) = serde_json::from_value::<protocol::StreamRequest>(env.payload) {
                ctrl.on_stream_request(r.lobby_code).await;
            }
        }
        "ice_servers" | "stream_answer" => {
            link.resolve(if env.kind == "ice_servers" { "ice_servers" } else { "stream_answer" }, Ok(env.payload));
        }
        "stream_viewers" => {
            if let Ok(v) = serde_json::from_value::<protocol::StreamViewers>(env.payload) {
                ctrl.on_viewers(v.viewers);
            }
        }
        "stream_idle_warning" => {
            if let Ok(w) = serde_json::from_value::<protocol::StreamIdleWarning>(env.payload) {
                ctrl.on_idle_warning(w.seconds_left);
            }
        }
        "low_layer" => {
            if let Ok(l) = serde_json::from_value::<protocol::LowLayer>(env.payload) {
                ctrl.on_low_layer(l.enabled);
            }
        }
        "stream_ended" => {
            let reason = env.payload.get("reason").and_then(|r| r.as_str()).unwrap_or("").to_string();
            ctrl.on_stream_ended(&reason).await;
        }
        "error" => {
            let Ok(e) = serde_json::from_value::<protocol::ProtoError>(env.payload) else { return false };
            let waiting = match e.reference.as_deref() {
                Some("ice") => link.resolve("ice_servers", Err(e.message.clone())),
                Some("publish") => link.resolve("stream_answer", Err(e.message.clone())),
                _ => false,
            };
            if e.code == "unauthorized" {
                return true;
            }
            // stream_not_found sem ninguém esperando é a resposta a um
            // stream_stop de limpeza: não esconde o erro de verdade.
            if !waiting && e.code != "stream_not_found" {
                ctrl.on_error(e.message).await;
            }
        }
        _ => {}
    }
    false
}

#[cfg(test)]
mod tests {
    use super::{hello, ws_url};
    use serde_json::json;

    #[test]
    fn app_hello_com_versao() {
        assert_eq!(hello("tok", "0.1.7"), json!({"token": "tok", "version": "0.1.7", "protocol": 2}));
    }

    #[test]
    fn monta_ws_url() {
        assert_eq!(ws_url("http://localhost:8080"), "ws://localhost:8080/ws/app");
        assert_eq!(ws_url("https://api.telinha.app/"), "wss://api.telinha.app/ws/app");
    }
}
