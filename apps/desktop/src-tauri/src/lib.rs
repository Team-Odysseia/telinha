mod audio;
mod capture;
mod client;
mod controller;
mod mode;
mod preview;
mod protocol;
mod publisher;
mod stats;
mod updater;
mod version;

use std::sync::Arc;

use tauri::menu::{Menu, MenuItem};
use tauri::tray::TrayIconBuilder;
use tauri::{AppHandle, Manager, RunEvent, State, WindowEvent};
use tauri_plugin_deep_link::DeepLinkExt;

use capture::Source;
use controller::{Controller, UiState, show_window};

/// Endereço do backend, embutido no build (ver build.rs).
const API_URL: &str = env!("TELINHA_API_URL");

type Ctrl<'a> = State<'a, Arc<Controller>>;

#[tauri::command]
async fn get_state(ctrl: Ctrl<'_>) -> Result<UiState, String> {
    Ok(ctrl.snapshot())
}

#[tauri::command]
async fn pair(code: String, ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().pair(&code).await
}

#[tauri::command]
async fn unpair(ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().stop_stream().await;
    ctrl.forget_token();
    Ok(())
}

#[tauri::command]
async fn list_sources() -> Result<Vec<Source>, String> {
    tauri::async_runtime::spawn_blocking(capture::list_sources).await.map_err(|e| e.to_string())
}

#[tauri::command]
async fn start_stream(source_id: String, audio: Option<audio::AudioChoice>, ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().start_stream(source_id, audio.unwrap_or_default()).await
}

/// Troca a tela e o áudio sem parar a transmissão.
#[tauri::command]
async fn switch_source(source_id: String, audio: Option<audio::AudioChoice>, ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().switch_source(source_id, audio.unwrap_or_default()).await
}

#[tauri::command]
async fn list_audio_apps() -> Result<Vec<audio::AudioApp>, String> {
    tauri::async_runtime::spawn_blocking(audio::list_apps).await.map_err(|e| e.to_string())
}

#[tauri::command]
fn get_audio_exclude(ctrl: Ctrl<'_>) -> Vec<String> {
    ctrl.audio_exclude()
}

#[tauri::command]
fn set_audio_exclude(list: Vec<String>, ctrl: Ctrl<'_>) {
    ctrl.set_audio_exclude(list)
}

/// Modo de conteúdo ("motion" ou "text"); transmitindo, troca na hora.
#[tauri::command]
async fn set_content_mode(mode: mode::ContentMode, ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().set_content_mode(mode).await
}

#[tauri::command]
async fn stop_stream(ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().stop_stream().await;
    Ok(())
}

#[tauri::command]
async fn confirm_pair(accept: bool, ctrl: Ctrl<'_>) -> Result<(), String> {
    match ctrl.take_pending_pair() {
        Some(code) if accept => ctrl.inner().pair(&code).await,
        _ => Ok(()),
    }
}

/// A janela passa a receber a prévia ao vivo (JPEG cru por quadro) por este canal.
#[tauri::command]
fn preview_subscribe(channel: tauri::ipc::Channel<tauri::ipc::InvokeResponseBody>, ctrl: Ctrl<'_>) {
    *ctrl.live_preview.lock().unwrap() = Some(channel);
}

/// A janela parou de mostrar a prévia (escondida, ou saiu da tela ao vivo).
#[tauri::command]
fn preview_unsubscribe(ctrl: Ctrl<'_>) {
    ctrl.live_preview.lock().unwrap().take();
}

/// Versão nova já baixada (None: nenhuma).
#[tauri::command]
fn pending_update(pending: State<'_, Arc<updater::Pending>>) -> Option<String> {
    pending.version()
}

/// Instala a versão baixada; o app fecha e reabre atualizado.
#[tauri::command]
async fn install_update(app: AppHandle, ctrl: Ctrl<'_>) -> Result<(), String> {
    ctrl.inner().stop_stream().await;
    let pending = app.state::<Arc<updater::Pending>>().inner().clone();
    pending.install(&app).map(|_| ())
}

/// "Verificar atualizações": consulta o backend e, se houver versão nova,
/// baixa, instala e reabre (aí não volta). Transmitindo, só com `force`.
#[tauri::command]
async fn check_update(force: Option<bool>, app: AppHandle) -> Result<updater::CheckResult, String> {
    Ok(updater::check_update(&app, force.unwrap_or(false)).await)
}

/// Pedido de pareamento por link que chegou antes de a interface ouvir o evento.
#[tauri::command]
async fn pending_pair(ctrl: Ctrl<'_>) -> Result<Option<String>, String> {
    Ok(ctrl.pending_pair())
}

fn pair_from_links(ctrl: &Arc<Controller>, links: impl IntoIterator<Item = String>) {
    for l in links {
        if let Some(code) = protocol::code_from_link(&l) {
            // Já pareado: um link de qualquer site não troca o pareamento sem perguntar.
            if ctrl.snapshot().paired {
                ctrl.ask_pair(code);
                continue;
            }
            let c = ctrl.clone();
            show_window(&c.app);
            tauri::async_runtime::spawn(async move {
                if let Err(e) = c.pair(&code).await {
                    log::warn!("pareamento falhou: {e}");
                    c.on_error(e).await;
                }
            });
        }
    }
}

/// Log no stderr e, depois de abrir, em <pasta de logs do app>/telinha.log
/// (no Windows o app não tem console; é o que um amigo manda quando algo dá errado).
static LOG_FILE: std::sync::OnceLock<std::sync::Mutex<std::fs::File>> = std::sync::OnceLock::new();

struct StderrLog;
impl log::Log for StderrLog {
    fn enabled(&self, m: &log::Metadata) -> bool {
        m.level() <= log::Level::Info
    }
    fn log(&self, r: &log::Record) {
        if self.enabled(r.metadata()) && r.target().starts_with("telinha") {
            eprintln!("[telinha] {} {}", r.level(), r.args());
            if let Some(f) = LOG_FILE.get() {
                use std::io::Write;
                let secs = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
                let _ = writeln!(f.lock().unwrap(), "{secs} {} {}", r.level(), r.args());
            }
        }
    }
    fn flush(&self) {}
}

fn open_log_file(app: &AppHandle) {
    let Ok(dir) = app.path().app_log_dir() else { return };
    let _ = std::fs::create_dir_all(&dir);
    let path = dir.join("telinha.log");
    // Recomeça quando passa de 2 MB.
    if std::fs::metadata(&path).map(|m| m.len() > 2_000_000).unwrap_or(false) {
        let _ = std::fs::remove_file(&path);
    }
    if let Ok(f) = std::fs::OpenOptions::new().create(true).append(true).open(&path) {
        let _ = LOG_FILE.set(std::sync::Mutex::new(f));
    }
}

fn tray(app: &AppHandle) -> tauri::Result<()> {
    let open = MenuItem::with_id(app, "open", "Abrir Telinha", true, None::<&str>)?;
    let stop = MenuItem::with_id(app, "stop", "Parar transmissão", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", "Sair", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&open, &stop, &quit])?;
    TrayIconBuilder::with_id("telinha")
        .icon(app.default_window_icon().cloned().expect("ícone"))
        .tooltip("Telinha")
        .menu(&menu)
        .on_menu_event(|app, e| match e.id.as_ref() {
            "open" => show_window(app),
            "stop" => {
                let c = app.state::<Arc<Controller>>().inner().clone();
                tauri::async_runtime::spawn(async move { c.stop_stream().await });
            }
            "quit" => {
                // Sair pela bandeja instala a atualização baixada, se houver.
                let app = app.clone();
                tauri::async_runtime::spawn(async move {
                    app.state::<Arc<Controller>>().inner().stop_stream().await;
                    let pending = app.state::<Arc<updater::Pending>>().inner().clone();
                    if let Err(e) = pending.install(&app) {
                        log::warn!("atualização: {e}");
                    }
                    app.exit(0);
                });
            }
            _ => {}
        })
        .build(app)?;
    Ok(())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let _ = log::set_logger(&StderrLog).map(|()| log::set_max_level(log::LevelFilter::Info));
    let args: Vec<String> = std::env::args().collect();
    let arg = |name: &str| args.iter().position(|a| a == name).and_then(|i| args.get(i + 1).cloned());
    let pair_code = arg("--pair");
    // Só para o E2E: fora do modo de teste, o app nunca começa a transmitir sozinho.
    let autostart = arg("--autostart").filter(|_| capture::test_sources());

    let app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, argv, _cwd| {
            show_window(app);
            let c = app.state::<Arc<Controller>>().inner().clone();
            pair_from_links(&c, argv);
        }))
        .plugin(tauri_plugin_deep_link::init())
        .plugin(tauri_plugin_store::Builder::new().build())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .setup(move |app| {
            open_log_file(app.handle());
            log::info!("Telinha {}", app.package_info().version);
            let ctrl = Controller::new(app.handle().clone(), API_URL.to_string(), autostart.clone());
            app.manage(ctrl.clone());
            // Exe portátil: sem instalador para registrar o telinha://, o app
            // se registra (HKCU) a cada abertura, apontando para onde está agora.
            #[cfg(windows)]
            if !cfg!(debug_assertions) {
                if let Err(e) = app.deep_link().register("telinha") {
                    log::warn!("telinha:// não registrado: {e}");
                }
            }
            let c = ctrl.clone();
            app.deep_link().on_open_url(move |ev| pair_from_links(&c, ev.urls().into_iter().map(|u| u.to_string())));
            if let Ok(Some(urls)) = app.deep_link().get_current() {
                pair_from_links(&ctrl, urls.into_iter().map(|u| u.to_string()));
            }
            if let Some(code) = pair_code.clone() {
                // --pair (testes e linha de comando) troca direto.
                let c = ctrl.clone();
                tauri::async_runtime::spawn(async move {
                    if let Err(e) = c.pair(&code).await {
                        log::warn!("pareamento falhou: {e}");
                        c.on_error(e).await;
                    }
                });
            }
            tray(app.handle())?;
            updater::spawn(app.handle().clone());
            log::info!("backend: {API_URL}");
            tauri::async_runtime::spawn(client::run(ctrl));
            Ok(())
        })
        .on_window_event(|w, e| {
            if let WindowEvent::CloseRequested { api, .. } = e {
                let _ = w.hide();
                api.prevent_close();
            }
        })
        .invoke_handler(tauri::generate_handler![get_state, pair, confirm_pair, pending_pair, pending_update, install_update, check_update, unpair, list_sources, start_stream, switch_source, set_content_mode, stop_stream, list_audio_apps, get_audio_exclude, set_audio_exclude, preview_subscribe, preview_unsubscribe])
        .build(tauri::generate_context!())
        .expect("erro ao iniciar o Telinha");
    app.run(|app, ev| {
        #[cfg(target_os = "macos")]
        if let RunEvent::Reopen { .. } = ev {
            show_window(app);
        }
        let _ = (app, ev);
    });
}
