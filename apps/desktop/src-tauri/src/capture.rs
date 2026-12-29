//! Captura de tela e janela (DesktopCapturer do libwebrtc) até o NativeVideoSource.
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use anyhow::{Result, anyhow};
use libwebrtc::desktop_capturer::{CaptureError, DesktopCaptureSourceType, DesktopCapturer, DesktopCapturerOptions};
use libwebrtc::native::yuv_helper;
use libwebrtc::video_frame::{I420Buffer, VideoBuffer, VideoFrame, VideoRotation};
use libwebrtc::video_source::native::NativeVideoSource;
use serde::Serialize;

use crate::preview::{self, PreviewFrame};
use crate::stats;

pub const MAX_W: i32 = 1280;
pub const MAX_H: i32 = 720;
const FRAME: Duration = Duration::from_millis(33);
/// Intervalo entre os quadros reduzidos guardados quando ninguém olha a prévia
/// ao vivo (só a foto da sala usa).
const PREVIEW_EVERY: Duration = Duration::from_secs(1);
/// Intervalo com a prévia ao vivo na tela (~15 fps; a janela do app não precisa de mais).
const LIVE_PREVIEW_EVERY: Duration = Duration::from_millis(66);

/// O que a captura divide com o publicador.
#[derive(Default)]
pub struct Shared {
    /// Último quadro reduzido (~640 px).
    pub preview: Mutex<Option<Arc<PreviewFrame>>>,
    /// Conta os quadros guardados em `preview` (para saber se há um novo).
    pub preview_seq: AtomicU64,
    /// A janela do app está mostrando a prévia ao vivo: guarda ~15 quadros por segundo.
    pub live: AtomicBool,
    /// Quadros que a captura deixou de pegar porque atrasou mais de 33 ms.
    pub late_frames: AtomicU64,
    /// Microssegundos gastos convertendo e reduzindo quadros (acumulado).
    pub busy_us: AtomicU64,
    /// Quadros que passaram pela conversão (acumulado).
    pub frames: AtomicU64,
    /// A tela ou janela capturada deixou de existir (ex.: o jogo fechou).
    pub source_gone: AtomicBool,
}

impl Shared {
    fn put_preview(&self, f: PreviewFrame) {
        if f.width > 0 {
            *self.preview.lock().unwrap() = Some(Arc::new(f));
            self.preview_seq.fetch_add(1, Ordering::SeqCst);
        }
    }

    /// Contadores para o `stats`.
    pub fn counters(&self) -> stats::CaptureCounters {
        stats::CaptureCounters {
            late: self.late_frames.load(Ordering::Relaxed),
            busy_us: self.busy_us.load(Ordering::Relaxed),
            frames: self.frames.load(Ordering::Relaxed),
        }
    }

    /// Conta um quadro processado que começou em `t0`.
    fn count_frame(&self, t0: Instant) {
        self.busy_us.fetch_add(t0.elapsed().as_micros() as u64, Ordering::Relaxed);
        self.frames.fetch_add(1, Ordering::Relaxed);
    }

    /// Hora de guardar outro quadro da prévia? Ao vivo, ~15 por segundo; senão um por segundo.
    fn preview_due(&self, last: &mut Option<Instant>) -> bool {
        preview_due(last, self.live.load(Ordering::Relaxed))
    }
}

fn preview_due(last: &mut Option<Instant>, live: bool) -> bool {
    let now = Instant::now();
    let every = if live { LIVE_PREVIEW_EVERY } else { PREVIEW_EVERY };
    if last.is_some_and(|t| now.duration_since(t) < every) {
        return false;
    }
    *last = Some(now);
    true
}

/// Quadros perdidos quando o laço está `behind` atrasado em relação ao relógio.
fn missed_frames(behind: Duration) -> u64 {
    (behind.as_nanos() / FRAME.as_nanos()) as u64
}

/// Espera a vez do próximo quadro; se atrasou, conta os quadros perdidos e segue do agora.
fn pace(next: &mut Instant, shared: &Shared) {
    *next += FRAME;
    let now = Instant::now();
    if *next > now {
        std::thread::sleep(*next - now);
    } else {
        let missed = missed_frames(now - *next);
        if missed > 0 {
            shared.late_frames.fetch_add(missed, Ordering::Relaxed);
        }
        *next = now;
    }
}

/// Erros temporários seguidos por mais tempo que isso: a fonte acabou.
const TEMPORARY_LIMIT: Duration = Duration::from_secs(3);
/// De quanto em quanto tempo conferir se a janela ainda existe.
const LIST_EVERY: Duration = Duration::from_secs(1);

/// Decide se a fonte capturada acabou, a partir dos resultados da captura e da
/// lista de janelas.
#[derive(Debug, Default)]
struct GoneCheck {
    permanent: bool,
    temporary_since: Option<Instant>,
    /// Vezes seguidas que a janela não apareceu numa lista não vazia.
    misses: u32,
}

impl GoneCheck {
    fn on_ok(&mut self) {
        self.temporary_since = None;
    }

    fn on_err(&mut self, permanent: bool, now: Instant) {
        if permanent {
            self.permanent = true;
        } else {
            self.temporary_since.get_or_insert(now);
        }
    }

    /// `Some(found)`: a janela está (ou não) na lista; `None`: lista vazia, sem como saber.
    fn on_listed(&mut self, found: Option<bool>) {
        match found {
            Some(true) => self.misses = 0,
            Some(false) => self.misses += 1,
            None => {}
        }
    }

    fn gone(&self, now: Instant) -> bool {
        self.permanent || self.misses >= 2 || self.temporary_since.is_some_and(|t| now.duration_since(t) >= TEMPORARY_LIMIT)
    }
}

/// Liga o sinal de fonte perdida, a menos que a captura esteja sendo parada.
fn report_gone(shared: &Shared, stopping: &AtomicBool) {
    if !stopping.load(Ordering::SeqCst) {
        shared.source_gone.store(true, Ordering::SeqCst);
    }
}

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

/// Quadro BGRA da captura → I420 no tamanho do envio (cabe em 720p).
pub fn to_i420(data: &[u8], stride: u32, fw: i32, fh: i32) -> I420Buffer {
    let mut full = I420Buffer::new(fw as u32, fh as u32);
    let (sy, su, sv) = full.strides();
    let (y, u, v) = full.data_mut();
    yuv_helper::argb_to_i420(data, stride, y, sy, u, su, v, sv, fw, fh);
    let (tw, th) = fit_720(fw, fh);
    if (tw, th) == (fw, fh) { full } else { full.scale(tw, th) }
}

/// Prévia reduzida (~640 px) a partir do quadro I420 que vai para o vídeo. Reduz
/// e converte para RGB com o libyuv (SIMD): ~1 ms em vez de ~17 ms tirando médias em RGB.
fn preview_of(buf: &mut I420Buffer) -> PreviewFrame {
    let (w, h) = (buf.width() as usize, buf.height() as usize);
    let tw = preview::LOCAL_W.min(w);
    let small;
    let src = if tw < w {
        let th = ((h * tw + w / 2) / w).max(1);
        small = buf.scale(tw as i32, th as i32);
        &small
    } else {
        &*buf
    };
    let (pw, ph) = (src.width() as usize, src.height() as usize);
    let (sy, su, sv) = src.strides();
    let (y, u, v) = src.data();
    // "ABGR" do libyuv = R,G,B,A na memória; o "ARGB→RGB24" copia os três primeiros bytes.
    let mut rgba = vec![0u8; pw * ph * 4];
    yuv_helper::i420_to_abgr(y, sy, u, su, v, sv, &mut rgba, (pw * 4) as u32, pw as i32, ph as i32);
    let mut rgb = vec![0u8; pw * ph * 3];
    yuv_helper::argb_to_rgb24(&rgba, (pw * 4) as u32, &mut rgb, (pw * 3) as u32, pw as i32, ph as i32);
    PreviewFrame { width: pw, height: ph, rgb }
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

/// Começa a capturar a fonte e entregar quadros ao vídeo (e à prévia em `shared`).
pub fn start(source_id: &str, video: NativeVideoSource, shared: Arc<Shared>) -> Result<Capture> {
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let id = source_id.to_string();
    // Captura nova (inclusive numa troca de tela): começa sem o sinal de fonte perdida.
    shared.source_gone.store(false, Ordering::SeqCst);
    let (ready_tx, ready_rx) = std::sync::mpsc::channel::<Result<()>>();
    let thread = std::thread::Builder::new()
        .name("telinha-capture".into())
        .spawn(move || {
            if (id == "synthetic" || id == "synthetic-gone") && test_sources() {
                let _ = ready_tx.send(Ok(()));
                synthetic(video, flag, &shared, (id == "synthetic-gone").then_some(10));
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
            let sh = shared.clone();
            let mut last_preview = None;
            let check = Arc::new(Mutex::new(GoneCheck::default()));
            let ck = check.clone();
            cap.start_capture(src, move |res| {
                match &res {
                    Ok(_) => ck.lock().unwrap().on_ok(),
                    Err(e) => ck.lock().unwrap().on_err(matches!(e, CaptureError::Permanent), Instant::now()),
                }
                if let Ok(f) = res {
                    let t0 = Instant::now();
                    let (fw, fh) = (f.width(), f.height());
                    if fw < 2 || fh < 2 {
                        return;
                    }
                    let mut buf = to_i420(f.data(), f.stride(), fw, fh);
                    if sh.preview_due(&mut last_preview) {
                        sh.put_preview(preview_of(&mut buf));
                    }
                    let mut frame = VideoFrame::new(VideoRotation::VideoRotation0, buf);
                    frame.timestamp_us = now_us();
                    sh.count_frame(t0);
                    video.capture_frame(&frame);
                }
            });
            let _ = ready_tx.send(Ok(()));
            let mut next = Instant::now();
            let mut listed_at = Instant::now();
            while !flag.load(Ordering::SeqCst) {
                cap.capture_frame();
                let now = Instant::now();
                if kind == "window" && now.duration_since(listed_at) >= LIST_EVERY {
                    listed_at = now;
                    let list = cap.get_source_list();
                    let found = (!list.is_empty()).then(|| list.iter().any(|s| s.id().to_string() == num));
                    check.lock().unwrap().on_listed(found);
                }
                if check.lock().unwrap().gone(now) {
                    log::warn!("a fonte {id} acabou; parando a captura");
                    report_gone(&shared, &flag);
                    break;
                }
                pace(&mut next, &shared);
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
/// Com `gone_after`, a fonte "some" depois desse número de quadros (janela fechada).
fn synthetic(video: NativeVideoSource, stop: Arc<AtomicBool>, shared: &Shared, gone_after: Option<u32>) {
    let (w, h) = (MAX_W as u32, MAX_H as u32);
    let mut t: u32 = 0;
    let mut next = Instant::now();
    let mut last_preview = None;
    while !stop.load(Ordering::SeqCst) {
        if gone_after.is_some_and(|n| t >= n) {
            let mut check = GoneCheck::default();
            check.on_err(true, Instant::now());
            if check.gone(Instant::now()) {
                report_gone(shared, &stop);
            }
            return;
        }
        let t0 = Instant::now();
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
        if shared.preview_due(&mut last_preview) {
            shared.put_preview(preview_of(&mut buf));
        }
        let mut frame = VideoFrame::new(VideoRotation::VideoRotation0, buf);
        frame.timestamp_us = now_us();
        shared.count_frame(t0);
        video.capture_frame(&frame);
        t = t.wrapping_add(1);
        pace(&mut next, shared);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn conta_quadros_atrasados() {
        assert_eq!(missed_frames(Duration::ZERO), 0);
        assert_eq!(missed_frames(Duration::from_millis(32)), 0);
        assert_eq!(missed_frames(Duration::from_millis(33)), 1);
        assert_eq!(missed_frames(Duration::from_millis(100)), 3);
    }

    #[test]
    fn previa_uma_por_segundo_ou_15_por_segundo_ao_vivo() {
        let mut last = None;
        assert!(preview_due(&mut last, false));
        assert!(!preview_due(&mut last, false));
        last = Some(Instant::now() - Duration::from_millis(1100));
        assert!(preview_due(&mut last, false));
        // Com a janela mostrando a prévia ao vivo, ~15 por segundo (não todo quadro:
        // reduzir custa CPU na thread da captura).
        last = None;
        assert!(preview_due(&mut last, true));
        assert!(!preview_due(&mut last, true));
        last = Some(Instant::now() - Duration::from_millis(70));
        assert!(preview_due(&mut last, true));
    }

    /// Quadro BGRA de uma cor só.
    fn bgra(w: usize, h: usize, px: [u8; 4]) -> Vec<u8> {
        px.iter().copied().cycle().take(w * h * 4).collect()
    }

    #[test]
    fn converte_bgra_no_tamanho_do_envio() {
        // Vermelho puro: Y ≈ 82, U ≈ 90, V ≈ 240 (BT.601, faixa limitada).
        for (w, h, tw, th) in [(1920, 1080, 1280, 720), (3840, 2160, 1280, 720), (800, 600, 800, 600), (2560, 1600, 1152, 720)] {
            let data = bgra(w, h, [0, 0, 255, 255]);
            let buf = to_i420(&data, (w * 4) as u32, w as i32, h as i32);
            assert_eq!((buf.width(), buf.height()), (tw, th), "{w}x{h}");
            let (y, u, v) = buf.data();
            for (plane, want) in [(y, 82i32), (u, 90), (v, 240)] {
                let px = plane[plane.len() / 2] as i32;
                assert!((px - want).abs() <= 3, "{w}x{h}: esperava ~{want}, veio {px}");
            }
        }
    }

    #[test]
    fn previa_sai_do_quadro_ja_reduzido() {
        let data = bgra(3840, 2160, [0, 0, 255, 255]);
        let mut buf = to_i420(&data, 3840 * 4, 3840, 2160);
        let p = preview_of(&mut buf);
        assert_eq!((p.width, p.height), (preview::LOCAL_W, preview::LOCAL_W * 9 / 16));
        let mid = (p.height / 2 * p.width + p.width / 2) * 3;
        let [r, g, b] = [p.rgb[mid] as i32, p.rgb[mid + 1] as i32, p.rgb[mid + 2] as i32];
        assert!(r > 240 && g < 15 && b < 15, "esperava vermelho, veio {r},{g},{b}");
    }

    #[test]
    fn previa_mantem_o_desenho() {
        // Metade esquerda vermelha, direita azul; de 720p e de uma janela pequena.
        for (w, h) in [(1280usize, 720usize), (400, 300)] {
            let mut data = Vec::with_capacity(w * h * 4);
            for _ in 0..h {
                for x in 0..w {
                    data.extend(if x < w / 2 { [0, 0, 255, 255] } else { [255, 0, 0, 255] });
                }
            }
            let mut buf = to_i420(&data, (w * 4) as u32, w as i32, h as i32);
            let p = preview_of(&mut buf);
            assert_eq!(p.width, w.min(preview::LOCAL_W));
            let row = p.height / 2 * p.width;
            let at = |x: usize| {
                let i = (row + x) * 3;
                [p.rgb[i], p.rgb[i + 1], p.rgb[i + 2]]
            };
            let (l, r) = (at(p.width / 4), at(p.width * 3 / 4));
            assert!(l[0] > 230 && l[2] < 25, "{w}x{h} esquerda {l:?}");
            assert!(r[2] > 230 && r[0] < 25, "{w}x{h} direita {r:?}");
        }
    }

    #[test]
    fn fonte_acabou_por_erro_permanente() {
        let t = Instant::now();
        let mut g = GoneCheck::default();
        g.on_ok();
        assert!(!g.gone(t));
        g.on_err(false, t);
        assert!(!g.gone(t));
        g.on_err(true, t);
        assert!(g.gone(t));
    }

    #[test]
    fn fonte_acabou_por_erros_temporarios_seguidos() {
        let t = Instant::now();
        let mut g = GoneCheck::default();
        g.on_err(false, t);
        g.on_err(false, t + Duration::from_secs(2));
        assert!(!g.gone(t + Duration::from_secs(2)));
        // Um quadro bom zera a contagem.
        g.on_ok();
        g.on_err(false, t + Duration::from_millis(2500));
        assert!(!g.gone(t + Duration::from_millis(3500)));
        assert!(g.gone(t + Duration::from_millis(5600)));
    }

    #[test]
    fn fonte_acabou_quando_some_da_lista_duas_vezes() {
        let t = Instant::now();
        let mut g = GoneCheck::default();
        g.on_listed(Some(false));
        assert!(!g.gone(t), "uma ausência só pode ser a lista mudando");
        g.on_listed(Some(true));
        g.on_listed(Some(false));
        assert!(!g.gone(t));
        // Lista vazia: não dá para saber (o macOS às vezes devolve vazio).
        g.on_listed(None);
        assert!(!g.gone(t));
        g.on_listed(Some(false));
        assert!(g.gone(t));
    }

    /// A captura de teste "synthetic-gone" some depois de alguns quadros: o sinal liga.
    #[test]
    fn janela_fechada_liga_o_sinal() {
        unsafe { std::env::set_var("TELINHA_TEST_SOURCES", "1") };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let _rt = rt.enter();
        let video = NativeVideoSource::new(libwebrtc::video_source::VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, true);
        let shared = Arc::new(Shared::default());
        let mut cap = start("synthetic-gone", video, shared.clone()).unwrap();
        std::thread::sleep(Duration::from_millis(800));
        assert!(shared.source_gone.load(Ordering::SeqCst), "a fonte sumiu e o sinal não ligou");
        cap.stop();
    }

    /// Parar a captura (trocar de tela) nunca liga o sinal, e uma captura nova começa com ele limpo.
    #[test]
    fn parar_ou_trocar_nao_liga_o_sinal() {
        unsafe { std::env::set_var("TELINHA_TEST_SOURCES", "1") };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let _rt = rt.enter();
        let video = NativeVideoSource::new(libwebrtc::video_source::VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, true);
        let shared = Arc::new(Shared::default());
        let mut cap = start("synthetic-gone", video.clone(), shared.clone()).unwrap();
        std::thread::sleep(Duration::from_millis(60));
        cap.stop();
        std::thread::sleep(Duration::from_millis(600));
        assert!(!shared.source_gone.load(Ordering::SeqCst), "parou e mesmo assim ligou o sinal");

        shared.source_gone.store(true, Ordering::SeqCst);
        let mut cap = start("synthetic", video, shared.clone()).unwrap();
        assert!(!shared.source_gone.load(Ordering::SeqCst), "a captura nova herdou o sinal");
        cap.stop();
    }

    #[test]
    fn escala_para_720p() {
        assert_eq!(fit_720(1920, 1080), (1280, 720));
        assert_eq!(fit_720(1440, 900), (1152, 720));
        assert_eq!(fit_720(2560, 1600), (1152, 720));
        assert_eq!(fit_720(800, 600), (800, 600));
        assert_eq!(fit_720(1001, 701), (1000, 700));
        assert_eq!(fit_720(3440, 1440), (1280, 536));
    }

    /// Trocar a fonte no meio da transmissão: a captura nova alimenta a mesma
    /// fonte de vídeo e o mesmo `Shared`, e a antiga para sem derrubar nada.
    #[test]
    fn troca_de_captura_mantem_os_quadros() {
        // SAFETY: só este teste lê a variável; os outros não dependem dela.
        unsafe { std::env::set_var("TELINHA_TEST_SOURCES", "1") };
        // A fonte de vídeo do libwebrtc agenda uma tarefa no tokio ao ser criada.
        let rt = tokio::runtime::Runtime::new().unwrap();
        let _rt = rt.enter();
        let video = NativeVideoSource::new(libwebrtc::video_source::VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, true);
        let shared = Arc::new(Shared::default());
        shared.live.store(true, Ordering::SeqCst);
        let mut first = start("synthetic", video.clone(), shared.clone()).unwrap();
        std::thread::sleep(Duration::from_millis(300));
        let before = shared.preview_seq.load(Ordering::SeqCst);
        assert!(before > 0, "a primeira captura não guardou quadros");
        let c = shared.counters();
        assert!(c.frames > 0, "a captura não contou os quadros");
        assert!(c.busy_us > 0, "a captura não mediu o tempo gasto");

        let mut second = start("synthetic", video.clone(), shared.clone()).unwrap();
        first.stop();
        let after_swap = shared.preview_seq.load(Ordering::SeqCst);
        std::thread::sleep(Duration::from_millis(300));
        assert!(shared.preview_seq.load(Ordering::SeqCst) > after_swap, "a captura nova não seguiu guardando quadros");
        second.stop();
        let stopped = shared.preview_seq.load(Ordering::SeqCst);
        std::thread::sleep(Duration::from_millis(150));
        assert_eq!(shared.preview_seq.load(Ordering::SeqCst), stopped, "parou mas seguiu capturando");
    }
}

#[cfg(test)]
mod bench {
    use super::*;
    fn avg(n: u32, mut f: impl FnMut()) -> f64 {
        f();
        let t = Instant::now();
        for _ in 0..n {
            f();
        }
        t.elapsed().as_secs_f64() * 1000.0 / n as f64
    }
    #[test]
    #[ignore]
    fn mede_to_i420() {
        for (w, h) in [(1920usize, 1080usize), (2560, 1440), (3840, 2160)] {
            let data = vec![90u8; w * h * 4];
            let (wi, hi) = (w as i32, h as i32);
            let alloc = avg(20, || { let _ = I420Buffer::new(w as u32, h as u32); });
            let mut full = I420Buffer::new(w as u32, h as u32);
            let conv = avg(20, || {
                let (sy, su, sv) = full.strides();
                let (y, u, v) = full.data_mut();
                yuv_helper::argb_to_i420(&data, (w * 4) as u32, y, sy, u, su, v, sv, wi, hi);
            });
            let (tw, th) = fit_720(wi, hi);
            let scale = avg(20, || { let _ = full.scale(tw, th); });
            let mut b = full.scale(tw, th);
            let prev = avg(20, || { let _ = preview_of(&mut b); });
            eprintln!("{w}x{h}: alloc {alloc:.2} ms, argb_to_i420 {conv:.2} ms, scale {scale:.2} ms, preview {prev:.2} ms");
        }
    }
}
