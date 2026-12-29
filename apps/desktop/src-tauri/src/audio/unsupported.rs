//! SO sem captura de áudio implementada: transmite sem áudio.
use anyhow::{Result, anyhow};

use super::{AudioApp, Sink};

pub fn list_apps() -> Vec<AudioApp> {
    Vec::new()
}

pub fn window_app(_window_id: &str) -> Option<String> {
    None
}

pub fn fingerprint(_include: bool, _patterns: &[String]) -> Vec<u32> {
    Vec::new()
}

pub fn start(_include: bool, _patterns: &[String], _sink: Sink) -> Result<Box<dyn FnOnce() + Send>> {
    Err(anyhow!("áudio ainda não disponível neste sistema"))
}
