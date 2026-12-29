//! Áudio da transmissão: escolha da fonte, captura por SO e envio ao libwebrtc.
//!
//! - Tela inteira (padrão): o computador todo, menos os apps de voz (lista de
//!   exclusão editável), para a call do Discord não vazar.
//! - Janela (padrão): só o app dono da janela.
//! - A pessoa pode trocar: sem áudio, sistema, ou uma lista de apps.

pub mod convert;
#[cfg(target_os = "macos")]
mod macos;
#[cfg(target_os = "macos")]
use macos as platform;
#[cfg(windows)]
mod windows;
#[cfg(windows)]
use windows as platform;
#[cfg(not(any(target_os = "macos", windows)))]
mod unsupported;
#[cfg(not(any(target_os = "macos", windows)))]
use unsupported as platform;

use std::borrow::Cow;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc;
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use anyhow::Result;
use libwebrtc::audio_frame::AudioFrame;
use libwebrtc::audio_source::native::NativeAudioSource;
use serde::{Deserialize, Serialize};

use convert::{BLOCK, CHANNELS, Converter, RATE};

/// Apps de voz excluídos do "sistema" por padrão (casamento sem diferenciar
/// maiúsculas com o bundle id no macOS ou o executável no Windows).
pub const DEFAULT_EXCLUDE: &[&str] = &["discord", "teamspeak", "ts3client", "fluxer"];

/// O que a pessoa escolheu para o áudio.
#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq)]
#[serde(tag = "mode", rename_all = "camelCase")]
pub enum AudioChoice {
    /// Padrão conforme a fonte de vídeo.
    #[default]
    Auto,
    None,
    System,
    Apps { apps: Vec<String> },
}

/// Um app que pode entrar no áudio.
#[derive(Debug, Clone, Serialize, PartialEq)]
pub struct AudioApp {
    pub id: String,
    pub name: String,
    pub playing: bool,
}

/// O que vai ser capturado de fato.
#[derive(Debug, Clone, PartialEq)]
pub enum Plan {
    None,
    /// Tudo menos os padrões dados.
    SystemExcept(Vec<String>),
    /// Só os apps dados.
    Apps(Vec<String>),
    /// Tom de 440 Hz (testes).
    Tone,
}

/// Decide o plano a partir da escolha e da fonte de vídeo.
pub fn plan(choice: &AudioChoice, video_source: &str, exclude: &[String], window_app: impl Fn(&str) -> Option<String>) -> Plan {
    match choice {
        AudioChoice::None => Plan::None,
        AudioChoice::System => Plan::SystemExcept(exclude.to_vec()),
        AudioChoice::Apps { apps } if apps.is_empty() => Plan::None,
        AudioChoice::Apps { apps } => Plan::Apps(apps.clone()),
        AudioChoice::Auto => {
            if video_source == "synthetic" {
                return Plan::Tone;
            }
            match video_source.split_once(':') {
                Some(("window", id)) => window_app(id).map(|a| Plan::Apps(vec![a])).unwrap_or(Plan::None),
                _ => Plan::SystemExcept(exclude.to_vec()),
            }
        }
    }
}

/// Apps abertos, com quem está tocando som.
pub fn list_apps() -> Vec<AudioApp> {
    let mut apps = platform::list_apps();
    apps.sort_by(|a, b| b.playing.cmp(&a.playing).then_with(|| a.name.to_lowercase().cmp(&b.name.to_lowercase())));
    apps
}

/// App dono da janela (id da fonte "window:<id>").
pub fn window_app(window_id: &str) -> Option<String> {
    platform::window_app(window_id)
}

/// Recebe áudio f32 intercalado de qualquer thread.
pub type Sink = Arc<dyn Fn(&[f32], usize, f64) + Send + Sync>;

/// Captura de áudio em andamento; para ao soltar.
pub struct AudioCapture {
    stop_platform: Option<Box<dyn FnOnce() + Send>>,
    stop: Arc<AtomicBool>,
    worker: Option<JoinHandle<()>>,
}

impl AudioCapture {
    pub fn stop(&mut self) {
        if let Some(f) = self.stop_platform.take() {
            f();
        }
        self.stop.store(true, Ordering::SeqCst);
        if let Some(w) = self.worker.take() {
            let _ = w.join();
        }
    }
}

impl Drop for AudioCapture {
    fn drop(&mut self) {
        self.stop();
    }
}

/// Começa a capturar conforme o plano e entregar ao `source` (48 kHz estéreo, sem fila).
pub fn start(plan: &Plan, source: NativeAudioSource) -> Result<Option<AudioCapture>> {
    if *plan == Plan::None {
        return Ok(None);
    }
    // A captura do SO só empurra para a fila; a conversão e o envio ficam numa thread própria.
    let (tx, rx) = mpsc::sync_channel::<(Vec<f32>, usize, f64)>(64);
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let worker = std::thread::Builder::new().name("telinha-audio".into()).spawn(move || {
        let mut conv = Converter::default();
        while !flag.load(Ordering::SeqCst) {
            let Ok((data, ch, rate)) = rx.recv_timeout(Duration::from_millis(200)) else { continue };
            conv.push(&data, ch, rate, |block| {
                let frame = AudioFrame {
                    data: Cow::Borrowed(block),
                    sample_rate: RATE,
                    num_channels: CHANNELS as u32,
                    samples_per_channel: BLOCK as u32,
                };
                if let Err(e) = futures_executor::block_on(source.capture_frame(&frame)) {
                    log::warn!("áudio: {e:?}");
                }
            });
        }
    })?;
    let sink: Sink = Arc::new(move |data: &[f32], ch: usize, rate: f64| {
        // Fila cheia (envio atrasado): descarta em vez de travar a captura.
        let _ = tx.try_send((data.to_vec(), ch, rate));
    });
    let stop_platform: Box<dyn FnOnce() + Send> = match plan {
        Plan::None => unreachable!(),
        Plan::Tone => tone(sink),
        Plan::SystemExcept(p) => platform::start(false, p, sink)?,
        Plan::Apps(p) => platform::start(true, p, sink)?,
    };
    Ok(Some(AudioCapture { stop_platform: Some(stop_platform), stop, worker: Some(worker) }))
}

/// Tom de 440 Hz em tempo real (fonte "synthetic" dos testes).
fn tone(sink: Sink) -> Box<dyn FnOnce() + Send> {
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let t = std::thread::spawn(move || {
        let mut n: u64 = 0;
        let start = Instant::now();
        let mut buf = vec![0f32; BLOCK * 2];
        while !flag.load(Ordering::SeqCst) {
            for i in 0..BLOCK {
                let v = (2.0 * std::f64::consts::PI * 440.0 * (n + i as u64) as f64 / RATE as f64).sin() as f32 * 0.3;
                buf[i * 2] = v;
                buf[i * 2 + 1] = v;
            }
            n += BLOCK as u64;
            sink(&buf, 2, RATE as f64);
            let due = start + Duration::from_micros(n * 1_000_000 / RATE as u64);
            if let Some(wait) = due.checked_duration_since(Instant::now()) {
                std::thread::sleep(wait);
            }
        }
    });
    Box::new(move || {
        stop.store(true, Ordering::SeqCst);
        let _ = t.join();
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn excl() -> Vec<String> {
        DEFAULT_EXCLUDE.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn padrao_conforme_a_fonte() {
        let w = |id: &str| (id == "42").then(|| "com.exemplo.Jogo".to_string());
        assert_eq!(plan(&AudioChoice::Auto, "screen:1", &excl(), w), Plan::SystemExcept(excl()));
        assert_eq!(plan(&AudioChoice::Auto, "window:42", &excl(), w), Plan::Apps(vec!["com.exemplo.Jogo".into()]));
        assert_eq!(plan(&AudioChoice::Auto, "window:7", &excl(), w), Plan::None);
        assert_eq!(plan(&AudioChoice::Auto, "synthetic", &excl(), w), Plan::Tone);
    }

    #[test]
    fn escolha_manual_vale_mais() {
        let w = |_: &str| Some("x".to_string());
        assert_eq!(plan(&AudioChoice::None, "screen:1", &excl(), w), Plan::None);
        assert_eq!(plan(&AudioChoice::System, "window:1", &excl(), w), Plan::SystemExcept(excl()));
        assert_eq!(plan(&AudioChoice::Apps { apps: vec![] }, "screen:1", &excl(), w), Plan::None);
        assert_eq!(plan(&AudioChoice::Apps { apps: vec!["a".into()] }, "screen:1", &excl(), w), Plan::Apps(vec!["a".into()]));
    }

    #[test]
    fn escolha_vem_do_json_da_interface() {
        let c: AudioChoice = serde_json::from_str(r#"{"mode":"apps","apps":["com.spotify.client"]}"#).unwrap();
        assert_eq!(c, AudioChoice::Apps { apps: vec!["com.spotify.client".into()] });
        let c: AudioChoice = serde_json::from_str(r#"{"mode":"auto"}"#).unwrap();
        assert_eq!(c, AudioChoice::Auto);
    }
}
