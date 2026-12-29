//! Versão do app e consulta de GET /api/version do backend.
use std::time::Duration;

use serde::Deserialize;

/// Versão mostrada e enviada no app_hello: "dev" em builds locais (debug ou
/// sem a versão do release, que o CI passa como 0.1.N > 0).
pub fn display_version(raw: &str, debug: bool) -> String {
    if debug || raw == "0.1.0" { "dev".into() } else { raw.to_string() }
}

/// Resposta de GET /api/version.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct VersionInfo {
    pub protocol: u32,
    #[serde(default)]
    pub server: String,
    /// Versão do app na última release (vazio: desconhecida).
    #[serde(default)]
    pub latest_app: String,
}

pub async fn fetch(api: &str) -> anyhow::Result<VersionInfo> {
    let res = reqwest::Client::builder()
        .timeout(Duration::from_secs(15))
        .build()?
        .get(format!("{}/api/version", api.trim_end_matches('/')))
        .send()
        .await?
        .error_for_status()?;
    Ok(res.json().await?)
}

fn parts(v: &str) -> Option<Vec<u64>> {
    let v = v.trim().trim_start_matches('v');
    let core = v.split(['-', '+']).next()?;
    core.split('.').map(|p| p.parse().ok()).collect()
}

/// `latest` é mais nova que `current`? (semver simples "0.1.N"; versões que não
/// dão para ler, como "dev", nunca são mais novas nem mais velhas).
pub fn is_newer(latest: &str, current: &str) -> bool {
    match (parts(latest), parts(current)) {
        (Some(mut l), Some(mut c)) => {
            let n = l.len().max(c.len());
            l.resize(n, 0);
            c.resize(n, 0);
            l > c
        }
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versao_dev() {
        assert_eq!(display_version("0.1.7", false), "0.1.7");
        assert_eq!(display_version("0.1.0", false), "dev");
        assert_eq!(display_version("0.1.7", true), "dev");
    }

    #[test]
    fn compara_versoes() {
        assert!(is_newer("0.1.12", "0.1.9"));
        assert!(is_newer("0.2.0", "0.1.99"));
        assert!(is_newer("v0.1.3", "0.1.2"));
        assert!(!is_newer("0.1.9", "0.1.12"));
        assert!(!is_newer("0.1.9", "0.1.9"));
        assert!(!is_newer("0.1", "0.1.0"));
        assert!(!is_newer("", "0.1.9"));
        assert!(!is_newer("0.1.9", "dev"));
        assert!(!is_newer("abc", "0.1.0"));
    }

    #[test]
    fn le_a_resposta() {
        let v: VersionInfo = serde_json::from_str(r#"{"protocol":2,"server":"abc1234","latestApp":"0.1.12"}"#).unwrap();
        assert_eq!(v, VersionInfo { protocol: 2, server: "abc1234".into(), latest_app: "0.1.12".into() });
        let v: VersionInfo = serde_json::from_str(r#"{"protocol":2}"#).unwrap();
        assert_eq!(v.latest_app, "");
    }
}
