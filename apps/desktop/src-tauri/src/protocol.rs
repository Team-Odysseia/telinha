//! Mensagens do WebSocket /ws/app (espelham internal/protocol do backend).
use serde::{Deserialize, Serialize};
use serde_json::Value;

/// Versão do protocolo (espelha ProtocolVersion de packages/protocol e do backend).
pub const PROTOCOL_VERSION: u32 = 2;

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct Envelope {
    #[serde(rename = "type")]
    pub kind: String,
    #[serde(default, skip_serializing_if = "Value::is_null")]
    pub payload: Value,
}

impl Envelope {
    pub fn new(kind: &str, payload: Value) -> Self {
        Self { kind: kind.to_string(), payload }
    }
}

/// Sala em que o navegador pareado está.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
#[serde(rename_all = "camelCase")]
pub struct AppLobby {
    pub code: String,
    pub name: String,
    pub nickname: String,
    pub can_share: bool,
    pub streaming: bool,
    /// Apelido de quem já transmite na sala (só cabe uma transmissão por vez).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub busy_by: Option<String>,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct AppState {
    pub paired: bool,
    #[serde(default)]
    pub lobby: Option<AppLobby>,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StreamRequest {
    pub lobby_code: String,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct ProtoError {
    pub code: String,
    #[serde(default)]
    pub message: String,
    #[serde(default, rename = "ref")]
    pub reference: Option<String>,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct IceServer {
    pub urls: Vec<String>,
    #[serde(default)]
    pub username: String,
    #[serde(default)]
    pub credential: String,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct IceServers {
    pub ice_servers: Vec<IceServer>,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StreamViewers {
    pub viewers: u32,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StreamIdleWarning {
    pub seconds_left: u32,
}

/// low_layer (servidor → app) e low_layer_ack (app → servidor): camada 360p (rid "b").
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct LowLayer {
    pub enabled: bool,
}

/// Normaliza o código digitado: maiúsculas, sem espaços, com hífen no meio.
pub fn normalize_code(raw: &str) -> String {
    let c: String = raw.chars().filter(|c| c.is_ascii_alphanumeric()).collect::<String>().to_uppercase();
    if c.len() == 8 { format!("{}-{}", &c[..4], &c[4..]) } else { c }
}

/// Extrai o código de um link telinha://pair?code=...
pub fn code_from_link(link: &str) -> Option<String> {
    let u = url::Url::parse(link).ok()?;
    if u.scheme() != "telinha" {
        return None;
    }
    u.query_pairs().find(|(k, _)| k == "code").map(|(_, v)| normalize_code(&v))
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn app_state_com_e_sem_sala() {
        let s: AppState = serde_json::from_value(json!({"paired": true, "lobby": {"code": "SALA0001", "name": "S", "nickname": "ana", "canShare": true, "streaming": false}})).unwrap();
        let l = s.lobby.unwrap();
        assert_eq!(l.can_share, true);
        assert_eq!(l.busy_by, None);
        let s: AppState = serde_json::from_value(json!({"paired": true, "lobby": {"code": "SALA0001", "name": "S", "nickname": "ana", "canShare": true, "streaming": false, "busyBy": "bia"}})).unwrap();
        assert_eq!(s.lobby.unwrap().busy_by.as_deref(), Some("bia"));
        let s: AppState = serde_json::from_value(json!({"paired": true, "lobby": null})).unwrap();
        assert!(s.lobby.is_none());
        let s: AppState = serde_json::from_value(json!({"paired": false})).unwrap();
        assert!(!s.paired);
    }

    #[test]
    fn stream_request_e_erro() {
        let r: StreamRequest = serde_json::from_value(json!({"lobbyCode": "SALA0001"})).unwrap();
        assert_eq!(r.lobby_code, "SALA0001");
        let e: ProtoError = serde_json::from_value(json!({"code": "share_forbidden", "message": "x", "ref": "publish"})).unwrap();
        assert_eq!(e.reference.as_deref(), Some("publish"));
    }

    #[test]
    fn envelope_sem_payload() {
        let s = serde_json::to_string(&Envelope::new("stream_ready", Value::Null)).unwrap();
        assert_eq!(s, r#"{"type":"stream_ready"}"#);
    }

    #[test]
    fn mesma_versao_do_protocolo_que_o_site() {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../../packages/protocol/src/index.ts");
        let ts = std::fs::read_to_string(path).unwrap();
        assert!(ts.contains(&format!("export const ProtocolVersion = {PROTOCOL_VERSION};")), "ProtocolVersion diferente em {path}");
    }

    #[test]
    fn low_layer() {
        let l: LowLayer = serde_json::from_value(json!({"enabled": true})).unwrap();
        assert!(l.enabled);
        assert_eq!(serde_json::to_value(LowLayer { enabled: false }).unwrap(), json!({"enabled": false}));
    }

    #[test]
    fn normaliza_codigo() {
        assert_eq!(normalize_code(" k7qm4tx2 "), "K7QM-4TX2");
        assert_eq!(normalize_code("K7QM-4TX2"), "K7QM-4TX2");
        assert_eq!(code_from_link("telinha://pair?code=k7qm-4tx2").as_deref(), Some("K7QM-4TX2"));
        assert_eq!(code_from_link("https://x/pair?code=K7QM4TX2"), None);
    }
}
