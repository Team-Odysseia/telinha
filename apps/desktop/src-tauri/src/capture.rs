//! Captura de tela e janela (DesktopCapturer do libwebrtc) até o NativeVideoSource.
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use anyhow::{Result, anyhow};
use libwebrtc::desktop_capturer::{DesktopCaptureSourceType, DesktopCapturer, DesktopCapturerOptions};
use libwebrtc::native::yuv_helper;
use libwebrtc::video_frame::{I420Buffer, VideoFrame, VideoRotation};
use libwebrtc::video_source::native::NativeVideoSource;
use serde::Serialize;

pub const MAX_W: i32 = 1280;
pub const MAX_H: i32 = 720;
const FRAME: Duration = Duration::from_millis(33);

#[derive(Debug, Clone, Serialize)]
pub struct Source {
    pub id: String,
    pub kind: &'static str,
    pub title: String,
}

/// Tamanho que cabe em 1280×720 mantendo a proporção (lados pares, sem ampliar).
pub fn fit_720(w: i32, h: i32) -> (i32, i32) {
    if w <= 0 || h <= 0 {
        return (2, 2);
    }
    let s = (MAX_W as f64 / w as f64).min(MAX_H as f64 / h as f64).min(1.0);
    let tw = ((w as f64 * s).round() as i32 & !1).max(2);
    let th = ((h as f64 * s).round() as i32 & !1).max(2);
    (tw, th)
}

pub fn test_sources() -> bool {
    std::env::var("TELINHA_TEST_SOURCES").as_deref() == Ok("1")
}

/// Lista telas e janelas que dá para transmitir.
pub fn list_sources() -> Vec<Source> {
    let mut out = Vec::new();
    for (kind, ty) in [("screen", DesktopCaptureSourceType::Screen), ("window", DesktopCaptureSourceType::Window)] {
        let Some(cap) = DesktopCapturer::new(DesktopCapturerOptions::new(ty)) else { continue };
        for (i, s) in cap.get_source_list().into_iter().enumerate() {
            let mut title = s.title();
            if title.trim().is_empty() {
                title = if kind == "screen" { format!("Tela {}", i + 1) } else { "Janela sem título".into() };
            }
            if kind == "window" && title == "Telinha" {
                continue;
            }
            out.push(Source { id: format!("{kind}:{}", s.id()), kind, title });
        }
    }
    if test_sources() {
        out.push(Source { id: "synthetic".into(), kind: "screen", title: "Padrão de teste".into() });
    }
    out
}

/// Captura em andamento; parar com stop() (ou ao soltar).
pub struct Capture {
    stop: Arc<AtomicBool>,
    thread: Option<JoinHandle<()>>,
}

impl Capture {
    pub fn stop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

impl Drop for Capture {
    fn drop(&mut self) {
        self.stop();
    }
}

/// Começa a capturar a fonte e entregar quadros ao vídeo.
pub fn start(source_id: &str, video: NativeVideoSource) -> Result<Capture> {
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let id = source_id.to_string();
    let (ready_tx, ready_rx) = std::sync::mpsc::channel::<Result<()>>();
    let thread = std::thread::Builder::new()
        .name("telinha-capture".into())
        .spawn(move || {
            if id == "synthetic" && test_sources() {
                let _ = ready_tx.send(Ok(()));
                synthetic(video, flag);
                return;
            }
            let (kind, num) = id.split_once(':').unwrap_or(("", ""));
            let ty = match kind {
                "screen" => DesktopCaptureSourceType::Screen,
                "window" => DesktopCaptureSourceType::Window,
                _ => {
                    let _ = ready_tx.send(Err(anyhow!("fonte desconhecida")));
                    return;
                }
            };
            let mut opts = DesktopCapturerOptions::new(ty);
            opts.set_include_cursor(true);
            let Some(mut cap) = DesktopCapturer::new(opts) else {
                let _ = ready_tx.send(Err(anyhow!("não foi possível abrir a captura")));
                return;
            };
            let src = cap.get_source_list().into_iter().find(|s| s.id().to_string() == num);
            if src.is_none() {
                let _ = ready_tx.send(Err(anyhow!("essa tela ou janela não existe mais")));
                return;
            }
            cap.start_capture(src, move |res| {
                if let Ok(f) = res {
                    let (fw, fh) = (f.width(), f.height());
                    if fw < 2 || fh < 2 {
                        return;
                    }
                    let mut full = I420Buffer::new(fw as u32, fh as u32);
                    let (sy, su, sv) = full.strides();
                    let (y, u, v) = full.data_mut();
                    yuv_helper::argb_to_i420(f.data(), f.stride(), y, sy, u, su, v, sv, fw, fh);
                    let (tw, th) = fit_720(fw, fh);
                    let mut frame = VideoFrame::new(VideoRotation::VideoRotation0, if (tw, th) == (fw, fh) { full } else { full.scale(tw, th) });
                    frame.timestamp_us = now_us();
                    video.capture_frame(&frame);
                }
            });
            let _ = ready_tx.send(Ok(()));
            let mut next = Instant::now();
            while !flag.load(Ordering::SeqCst) {
                cap.capture_frame();
                next += FRAME;
                let now = Instant::now();
                if next > now {
                    std::thread::sleep(next - now);
                } else {
                    next = now;
                }
            }
        })?;
    match ready_rx.recv_timeout(Duration::from_secs(10)) {
        Ok(Ok(())) => Ok(Capture { stop, thread: Some(thread) }),
        Ok(Err(e)) => Err(e),
        Err(_) => Err(anyhow!("a captura não começou")),
    }
}

fn now_us() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_micros() as i64).unwrap_or(0)
}

/// Padrão animado para testes (TELINHA_TEST_SOURCES=1).
fn synthetic(video: NativeVideoSource, stop: Arc<AtomicBool>) {
    let (w, h) = (MAX_W as u32, MAX_H as u32);
    let mut t: u32 = 0;
    let mut next = Instant::now();
    while !stop.load(Ordering::SeqCst) {
        let mut buf = I420Buffer::new(w, h);
        let (sy, _, _) = buf.strides();
        let (y, u, v) = buf.data_mut();
        let bar = (t * 8) % w;
        for row in 0..h {
            let line = &mut y[(row * sy) as usize..(row * sy + w) as usize];
            for (x, p) in line.iter_mut().enumerate() {
                let x = x as u32;
                *p = if x >= bar && x < bar + 64 { 235 } else { ((x + row + t) % 200 + 16) as u8 };
            }
        }
        u.fill(((t * 2) % 256) as u8);
        v.fill(128);
        let mut frame = VideoFrame::new(VideoRotation::VideoRotation0, buf);
        frame.timestamp_us = now_us();
        video.capture_frame(&frame);
        t = t.wrapping_add(1);
        next += FRAME;
        let now = Instant::now();
        if next > now {
            std::thread::sleep(next - now);
        } else {
            next = now;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::fit_720;

    #[test]
    fn escala_para_720p() {
        assert_eq!(fit_720(1920, 1080), (1280, 720));
        assert_eq!(fit_720(1440, 900), (1152, 720));
        assert_eq!(fit_720(2560, 1600), (1152, 720));
        assert_eq!(fit_720(800, 600), (800, 600));
        assert_eq!(fit_720(1001, 701), (1000, 700));
        assert_eq!(fit_720(3440, 1440), (1280, 536));
    }
}
