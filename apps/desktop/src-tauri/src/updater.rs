//! Atualização automática (só no Windows, onde há release no CI).
//!
//! Checa ao abrir e a cada 6 h; baixa em segundo plano e avisa a interface.
//! Instala quando a pessoa pede ("Atualizar agora") ou ao sair pela bandeja,
//! nunca no meio de uma transmissão.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_updater::{Update, UpdaterExt};

const EVERY: Duration = Duration::from_secs(6 * 60 * 60);

/// Atualização baixada e pronta para instalar.
#[derive(Default)]
pub struct Pending(Mutex<Option<(Update, Vec<u8>)>>);

impl Pending {
    pub fn version(&self) -> Option<String> {
        self.0.lock().unwrap().as_ref().map(|(u, _)| u.version.clone())
    }

    /// Instala a atualização pendente. No Windows o instalador fecha o app.
    pub fn install(&self, app: &AppHandle) -> Result<bool, String> {
        let Some((update, bytes)) = self.0.lock().unwrap().take() else { return Ok(false) };
        update.install(bytes).map_err(|e| e.to_string())?;
        app.restart();
    }
}

pub fn spawn(app: AppHandle) {
    app.manage(Arc::new(Pending::default()));
    if !cfg!(windows) {
        return;
    }
    tauri::async_runtime::spawn(async move {
        loop {
            if let Err(e) = check(&app).await {
                log::warn!("atualização: {e}");
            }
            tokio::time::sleep(EVERY).await;
        }
    });
}

async fn check(app: &AppHandle) -> anyhow::Result<()> {
    let pending = app.state::<Arc<Pending>>().inner().clone();
    if pending.version().is_some() {
        return Ok(());
    }
    let Some(update) = app.updater()?.check().await? else { return Ok(()) };
    log::info!("baixando a versão {}", update.version);
    let bytes = update.download(|_, _| {}, || {}).await?;
    let version = update.version.clone();
    *pending.0.lock().unwrap() = Some((update, bytes));
    let _ = app.emit("update-ready", version);
    Ok(())
}
