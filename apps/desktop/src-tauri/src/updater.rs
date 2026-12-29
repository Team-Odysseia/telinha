//! Atualizações do app (só no Windows, onde há release no CI).
//!
//! Quem diz se há versão nova é o backend (GET /api/version, `latestApp`),
//! consultado ao conectar e a cada 6 h; havendo, o exe novo é baixado em
//! segundo plano pelo updater do Tauri (que confere a assinatura) e a
//! interface é avisada (`update-ready`). "Verificar atualizações"
//! (`check_update`) faz o mesmo caminho na hora e já instala.
//!
//! O app é um exe portátil: instalar é gravar o exe novo ao lado do atual,
//! trocar os dois (self-replace) e reabrir. Nunca no meio de uma transmissão
//! sem a pessoa confirmar.

use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use anyhow::anyhow;
use serde::Serialize;
use serde_json::json;
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_updater::{Update, Updater, UpdaterExt};

use crate::controller::Controller;
use crate::version;

const EVERY: Duration = Duration::from_secs(6 * 60 * 60);

/// Atualização baixada e pronta para instalar.
#[derive(Default)]
pub struct Pending {
    slot: Mutex<Option<(Update, Vec<u8>)>>,
    /// Um download por vez (checagem automática e botão ao mesmo tempo).
    busy: tokio::sync::Mutex<()>,
}

impl Pending {
    pub fn version(&self) -> Option<String> {
        self.slot.lock().unwrap().as_ref().map(|(u, _)| u.version.clone())
    }

    /// Instala a atualização baixada e reabre o app (não volta se der certo).
    /// Ok(false): não havia nada baixado.
    pub fn install(&self, app: &AppHandle) -> Result<bool, String> {
        let Some((update, bytes)) = self.slot.lock().unwrap().take() else { return Ok(false) };
        if let Err(e) = install_bytes(&update, &bytes) {
            *self.slot.lock().unwrap() = Some((update, bytes));
            return Err(e);
        }
        log::info!("atualizado para {}; reabrindo", update.version);
        app.restart();
    }
}

/// Grava o exe novo ao lado do atual e troca os dois.
#[cfg(windows)]
fn install_bytes(_update: &Update, bytes: &[u8]) -> Result<(), String> {
    const MOVE: &str = "Não deu para atualizar: o Telinha não consegue gravar na pasta onde está. \
        Mova o Telinha.exe para uma pasta sua, como Documentos ou Área de Trabalho, e abra de novo.";
    let exe = std::env::current_exe().map_err(|e| format!("Não deu para achar o Telinha.exe: {e}"))?;
    let dir = exe.parent().ok_or("Não deu para achar a pasta do Telinha.exe.")?;
    let new = dir.join("Telinha.novo.exe");
    std::fs::write(&new, bytes).map_err(|e| {
        log::warn!("gravar {}: {e}", new.display());
        MOVE.to_string()
    })?;
    let replaced = self_replace::self_replace(&new);
    let _ = std::fs::remove_file(&new);
    replaced.map_err(|e| {
        log::warn!("trocar o exe: {e}");
        MOVE.to_string()
    })
}

/// Fora do Windows não há release; usa o instalador padrão do updater.
#[cfg(not(windows))]
fn install_bytes(update: &Update, bytes: &[u8]) -> Result<(), String> {
    update.install(bytes).map_err(|e| e.to_string())
}

/// Updater do exe portátil (no latest.json, a chave windows-x86_64-portable).
fn updater(app: &AppHandle) -> tauri_plugin_updater::Result<Updater> {
    let b = app.updater_builder();
    #[cfg(windows)]
    let b = b.target("windows-x86_64-portable");
    b.build()
}

pub fn spawn(app: AppHandle) {
    app.manage(Arc::new(Pending::default()));
    // A primeira checagem é ao conectar (Controller::on_connected).
    tauri::async_runtime::spawn(async move {
        loop {
            tokio::time::sleep(EVERY).await;
            background_check(&app).await;
        }
    });
}

fn ctrl(app: &AppHandle) -> Arc<Controller> {
    app.state::<Arc<Controller>>().inner().clone()
}

/// Atualização automática: só no Windows e fora de builds locais ("dev").
fn auto_updates(current: &str) -> bool {
    cfg!(windows) && current != "dev"
}

/// Consulta a versão no backend e, se houver nova, baixa em segundo plano.
pub async fn background_check(app: &AppHandle) {
    let c = ctrl(app);
    let info = match c.refresh_version().await {
        Ok(i) => i,
        Err(e) => {
            log::warn!("versão: {e:#}");
            return;
        }
    };
    if !auto_updates(&c.app_version) || !version::is_newer(&info.latest_app, &c.app_version) {
        return;
    }
    if let Err(e) = download(app, &info.latest_app, false).await {
        log::warn!("atualização: {e:#}");
    }
}

/// Baixa a versão `latest` (se ainda não estiver baixada) e avisa `update-ready`.
/// Com `progress`, emite `update-progress` {downloaded, total}.
async fn download(app: &AppHandle, latest: &str, progress: bool) -> anyhow::Result<()> {
    let pending = app.state::<Arc<Pending>>().inner().clone();
    let _busy = pending.busy.lock().await;
    if pending.version().is_some_and(|v| !version::is_newer(latest, &v)) {
        return Ok(());
    }
    let Some(update) = updater(app)?.check().await? else {
        return Err(anyhow!("a versão {latest} ainda não está disponível para download"));
    };
    log::info!("baixando a versão {}", update.version);
    let mut downloaded: u64 = 0;
    let mut last = Instant::now() - Duration::from_secs(1);
    let bytes = update
        .download(
            |chunk, total| {
                downloaded += chunk as u64;
                if progress && (last.elapsed() >= Duration::from_millis(200) || Some(downloaded) == total) {
                    last = Instant::now();
                    let _ = app.emit("update-progress", json!({ "downloaded": downloaded, "total": total }));
                }
            },
            || {},
        )
        .await?;
    let version = update.version.clone();
    *pending.slot.lock().unwrap() = Some((update, bytes));
    let _ = app.emit("update-ready", version);
    Ok(())
}

/// Resultado de "Verificar atualizações".
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CheckResult {
    /// "latest" | "dev" | "needs_confirm" | "error"
    pub status: &'static str,
    pub current: String,
    pub latest: Option<String>,
    pub message: Option<String>,
}

/// Verifica no backend; se houver versão nova, baixa, para a transmissão,
/// instala e reabre (aí não volta). Transmitindo e sem `force`: pede confirmação.
pub async fn check_update(app: &AppHandle, force: bool) -> CheckResult {
    let c = ctrl(app);
    let current = c.app_version.clone();
    let result = |status, latest: Option<String>, message: Option<String>| CheckResult { status, current: current.clone(), latest, message };
    let info = c.refresh_version().await;
    if current == "dev" {
        let latest = info.ok().map(|i| i.latest_app).filter(|v| !v.is_empty());
        return result("dev", latest, None);
    }
    let info = match info {
        Ok(i) => i,
        Err(e) => {
            log::warn!("versão: {e:#}");
            return result("error", None, Some("Não foi possível falar com o servidor do Telinha.".into()));
        }
    };
    let latest = Some(info.latest_app).filter(|v| !v.is_empty());
    let Some(new) = latest.clone().filter(|l| version::is_newer(l, &current)) else {
        return result("latest", latest, None);
    };
    if !auto_updates(&current) {
        return result("error", latest, Some("A atualização automática só existe no Windows.".into()));
    }
    let live = c.snapshot().streaming != "idle";
    if live && !force {
        return result("needs_confirm", latest, None);
    }
    if let Err(e) = download(app, &new, true).await {
        log::warn!("atualização: {e:#}");
        return result("error", latest, Some(format!("Não foi possível baixar a versão {new}: {e}")));
    }
    if live {
        c.stop_stream().await;
    }
    let pending = app.state::<Arc<Pending>>().inner().clone();
    match pending.install(app) {
        Err(e) => result("error", latest, Some(e)),
        Ok(_) => result("error", latest, Some("A atualização baixada não foi encontrada. Tente de novo.".into())),
    }
}
