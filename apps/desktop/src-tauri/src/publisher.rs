//! Publica o vídeo na Cloudflare (via backend) em simulcast 720p/360p.
//!
//! A camada 360p (rid "b") começa desligada e é ligada quando o servidor pede
//! (low_layer). Enquanto transmite, manda a prévia (app e sala) e os números
//! dos gráficos (evento `stats`).
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};

use anyhow::{Context, Result, anyhow};
use libwebrtc::peer_connection::{OfferOptions, PeerConnection, PeerConnectionState};
use libwebrtc::peer_connection_factory::{IceServer, PeerConnectionFactory, RtcConfiguration, native::PeerConnectionFactoryExt};
use libwebrtc::prelude::*;
use libwebrtc::rtp_parameters::{Priority, RtpEncodingParameters};
use libwebrtc::rtp_sender::RtpSender;
use libwebrtc::rtp_transceiver::{RtpTransceiverDirection, RtpTransceiverInit};
use libwebrtc::session_description::{SdpType, SessionDescription};
use libwebrtc::video_source::VideoResolution;
use libwebrtc::audio_source::AudioSourceOptions;
use libwebrtc::audio_source::native::NativeAudioSource;
use libwebrtc::video_source::native::NativeVideoSource;
use serde_json::json;
use tauri::ipc::InvokeResponseBody;
use tauri::{AppHandle, Emitter};
use tokio::task::JoinHandle;

use crate::audio::{self, AudioCapture, Plan};
use crate::capture::{self, Capture, MAX_H, MAX_W};
use crate::client::Link;
use crate::mode::ContentMode;
use crate::preview::{self, PreviewFrame};
use crate::protocol::{self, Envelope};
use crate::stats;

/// Intervalo mínimo entre as fotos enviadas à sala (o servidor ignora < 2 s).
const ROOM_PREVIEW_EVERY: Duration = Duration::from_millis(59_900);

pub(crate) fn encoding(rid: &str, bitrate: u64, scale: f64, active: bool) -> RtpEncodingParameters {
    RtpEncodingParameters {
        active,
        max_bitrate: Some(bitrate),
        max_framerate: Some(30.0),
        // Só a prioridade padrão (Low) é aceita no simulcast deste libwebrtc: outra
        // dá "unimplemented parameter" no add_transceiver.
        priority: Priority::Low,
        rid: rid.to_string(),
        scale_resolution_down_by: Some(scale),
        scalability_mode: None,
        has_ssrc: false,
        ssrc: 0,
    }
}

/// Opus estéreo a ~128 kbps: o navegador e a Cloudflare só mandam/aceitam
/// estéreo se o fmtp do Opus disser (o padrão do WebRTC é mono de voz).
fn opus_stereo(sdp: &str) -> String {
    let pt = sdp.lines().find_map(|l| {
        let rest = l.strip_prefix("a=rtpmap:")?;
        let (pt, codec) = rest.split_once(' ')?;
        codec.to_ascii_lowercase().starts_with("opus/").then(|| pt.to_string())
    });
    let Some(pt) = pt else { return sdp.to_string() };
    let prefix = format!("a=fmtp:{pt} ");
    let want = "stereo=1;sprop-stereo=1;maxaveragebitrate=128000";
    if !sdp.contains(&prefix) {
        // Sem fmtp do Opus: cria um logo depois do rtpmap.
        let rtpmap = format!("a=rtpmap:{pt} ");
        return sdp
            .split("\r\n")
            .flat_map(|l| if l.starts_with(&rtpmap) { vec![l.to_string(), format!("{prefix}{want}")] } else { vec![l.to_string()] })
            .collect::<Vec<_>>()
            .join("\r\n");
    }
    let mut out: Vec<String> = Vec::new();
    for l in sdp.split("\r\n") {
        if let Some(params) = l.strip_prefix(&prefix) {
            let mut p: Vec<String> = params.split(';').map(|s| s.trim().to_string()).filter(|s| !s.is_empty()).collect();
            for (k, v) in [("stereo", "1"), ("sprop-stereo", "1"), ("maxaveragebitrate", "128000")] {
                p.retain(|x| !x.starts_with(&format!("{k}=")));
                p.push(format!("{k}={v}"));
            }
            out.push(format!("{prefix}{}", p.join(";")));
        } else {
            out.push(l.to_string());
        }
    }
    out.join("\r\n")
}

/// Liga ou desliga a camada `rid` nos parâmetros do sender (false: não existe).
fn set_active(p: &mut libwebrtc::rtp_parameters::RtpParameters, rid: &str, active: bool) -> bool {
    let mut found = false;
    for e in p.encodings.iter_mut().filter(|e| e.rid == rid) {
        e.active = active;
        found = true;
    }
    found
}

/// Transmissão em andamento.
pub struct Publisher {
    pc: PeerConnection,
    capture: Capture,
    audio: Option<AudioCapture>,
    /// Fontes do WebRTC: trocar a tela ou o áudio no meio da transmissão só troca
    /// a captura que as alimenta, sem renegociar.
    video: NativeVideoSource,
    audio_source: NativeAudioSource,
    shared: Arc<capture::Shared>,
    video_sender: RtpSender,
    /// Camada 360p ligada agora.
    low: Arc<AtomicBool>,
    /// Números e foto da sala; abortada no close.
    monitor: JoinHandle<()>,
    /// Prévia ao vivo para a janela do app; abortada no close.
    live_preview: JoinHandle<()>,
    /// Aviso quando o áudio pedido não pôde ser capturado (o vídeo segue).
    pub audio_warning: Option<String>,
}

impl Publisher {
    /// Captura a fonte, negocia com o backend e espera conectar.
    /// `lobby_code`: sala em que transmitir. `on_fail` é chamado se a conexão
    /// de vídeo cair depois de conectada; `on_source_gone`, se a tela ou janela
    /// capturada deixar de existir (ex.: o jogo fechou).
    pub async fn start(
        app: &AppHandle,
        factory: &PeerConnectionFactory,
        link: &Arc<Link>,
        source_id: &str,
        audio_plan: Plan,
        lobby_code: &str,
        mode: ContentMode,
        live_sink: Arc<preview::LiveSink>,
        on_fail: impl FnOnce() + Send + 'static,
        on_source_gone: impl FnOnce() + Send + 'static,
    ) -> Result<Self> {
        let ice = link.request(Envelope::new("ice_request", json!({})), "ice_servers").await?;
        let ice: protocol::IceServers = serde_json::from_value(ice).context("ice_servers inválido")?;
        let mut cfg = RtcConfiguration::default();
        cfg.ice_servers = ice
            .ice_servers
            .into_iter()
            .map(|s| IceServer { urls: s.urls, username: s.username, password: s.credential })
            .collect();
        let pc = factory.create_peer_connection(cfg)?;

        let m = mode.params();
        let video = NativeVideoSource::new(VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, m.screencast);
        let track = factory.create_video_track("telinha-video", video.clone());
        let tr = pc.add_transceiver(
            MediaStreamTrack::Video(track),
            RtpTransceiverInit {
                direction: RtpTransceiverDirection::SendOnly,
                stream_ids: vec!["telinha".into()],
                // As duas entram ativas na oferta; o 360p é desligado logo depois
                // da resposta (ver abaixo) e só volta quando o servidor pedir.
                send_encodings: vec![encoding("a", m.high_bps, 1.0, true), encoding("b", m.low_bps, 2.0, true)],
            },
        )?;
        let (state_tx, mut state_rx) = tokio::sync::mpsc::unbounded_channel();
        pc.on_connection_state_change(Some(Box::new(move |s| {
            let _ = state_tx.send(s);
        })));

        let video_sender = tr.sender();
        let shared = Arc::new(capture::Shared::default());
        let src = source_id.to_string();
        let sh = shared.clone();
        let v = video.clone();
        let capture = tokio::task::spawn_blocking(move || capture::start(&src, v, sh)).await??;

        // Áudio: a faixa existe sempre (com "Sem áudio" fica em silêncio), para dar
        // para ligar ou trocar o áudio no meio da transmissão sem renegociar.
        // A captura começa antes de negociar; se falhar, segue só com vídeo.
        let audio_source = NativeAudioSource::new(AudioSourceOptions::default(), audio::convert::RATE, audio::convert::CHANNELS as u32, 0);
        let track = factory.create_audio_track("telinha-audio", audio_source.clone());
        let at = pc.add_transceiver(
            MediaStreamTrack::Audio(track),
            RtpTransceiverInit {
                direction: RtpTransceiverDirection::SendOnly,
                stream_ids: vec!["telinha".into()],
                send_encodings: vec![RtpEncodingParameters {
                    active: true,
                    max_bitrate: Some(128_000),
                    max_framerate: None,
                    priority: Priority::High,
                    rid: String::new(),
                    scale_resolution_down_by: None,
                    scalability_mode: None,
                    has_ssrc: false,
                    ssrc: 0,
                }],
            },
        )?;
        let audio_mid = Some(at);
        let (audio_capture, audio_warning) = start_audio(audio_plan, audio_source.clone()).await;

        let offer = pc.create_offer(OfferOptions::default()).await?;
        let sdp = offer.to_string();
        pc.set_local_description(offer).await?;
        let mid = tr.mid().context("sem mid de vídeo")?;
        let mut start = json!({"offer": sdp, "videoMid": mid, "lobbyCode": lobby_code, "lowOnDemand": true});
        if let Some(at) = &audio_mid {
            start["audioMid"] = json!(at.mid().context("sem mid de áudio")?);
        }
        let ans = link.request(Envelope::new("stream_start", start), "stream_answer").await?;
        let answer = ans.get("answer").and_then(|a| a.as_str()).context("stream_answer sem SDP")?;
        let answer = if audio_mid.is_some() { opus_stereo(answer) } else { answer.to_string() };
        pc.set_remote_description(SessionDescription::parse(&answer, SdpType::Answer).map_err(|e| anyhow!("{e:?}"))?)
            .await?;

        // 360p sob demanda: desliga já. Não sai inativo na oferta porque aí o
        // a=simulcast o marca como pausado (~b), e ligar depois sem renegociar
        // poderia não ser encaminhado pela Cloudflare.
        // Junto vai a preferência do modo (segurar FPS ou nitidez); se o sender
        // recusar, tenta de novo só desligando o 360p.
        let mut params = video_sender.parameters();
        mode.apply(&mut params);
        let mut found = set_active(&mut params, "b", false);
        let mut applied = video_sender.set_parameters(params).is_ok();
        if !applied {
            log::warn!("o sender recusou os parâmetros do modo {mode:?}; seguindo sem eles");
            let mut params = video_sender.parameters();
            found = set_active(&mut params, "b", false);
            applied = video_sender.set_parameters(params).is_ok();
        }
        let low_on = !(found && applied);
        if low_on {
            log::warn!("não deu para desligar a camada 360p; ela segue ligada");
        }

        let connected = tokio::time::timeout(Duration::from_secs(15), async {
            while let Some(s) = state_rx.recv().await {
                match s {
                    PeerConnectionState::Connected => return Ok(()),
                    PeerConnectionState::Failed | PeerConnectionState::Closed => return Err(anyhow!("a conexão de vídeo falhou")),
                    _ => {}
                }
            }
            Err(anyhow!("a conexão de vídeo fechou"))
        })
        .await;
        match connected {
            Ok(Ok(())) => {}
            Ok(Err(e)) => return Err(e),
            Err(_) => return Err(anyhow!("a conexão de vídeo não completou (firewall?)")),
        }
        link.send(Envelope::new("stream_ready", serde_json::Value::Null));
        tokio::spawn(async move {
            while let Some(s) = state_rx.recv().await {
                if s == PeerConnectionState::Failed {
                    on_fail();
                    return;
                }
                if s == PeerConnectionState::Closed {
                    return;
                }
            }
        });
        let low = Arc::new(AtomicBool::new(low_on));
        let live_preview = spawn_live_preview(shared.clone(), live_sink);
        let monitor = spawn_monitor(app.clone(), link.clone(), pc.clone(), shared.clone(), low.clone(), Box::new(on_source_gone));
        Ok(Self {
            pc,
            capture,
            audio: audio_capture,
            video,
            audio_source,
            shared,
            video_sender,
            low,
            monitor,
            live_preview,
            audio_warning,
        })
    }

    /// Troca o modo no meio da transmissão, sem renegociar: a faixa nova (com a fonte
    /// marcada como tela ou não) entra no lugar da antiga no mesmo sender. A captura
    /// já deve estar alimentando `video`; a fonte antiga é devolvida.
    pub fn set_mode(&mut self, factory: &PeerConnectionFactory, mode: ContentMode, video: NativeVideoSource) -> Result<NativeVideoSource> {
        let track = factory.create_video_track("telinha-video", video.clone());
        self.video_sender.set_track(Some(MediaStreamTrack::Video(track))).map_err(|e| anyhow!("{e:?}"))?;
        let mut p = self.video_sender.parameters();
        mode.apply(&mut p);
        if let Err(e) = self.video_sender.set_parameters(p) {
            log::warn!("o sender recusou os parâmetros do modo {mode:?}: {e:?}");
        }
        Ok(std::mem::replace(&mut self.video, video))
    }

    /// O que uma captura nova precisa para alimentar esta transmissão.
    pub fn video_target(&self) -> (NativeVideoSource, Arc<capture::Shared>) {
        (self.video.clone(), self.shared.clone())
    }

    pub fn audio_target(&self) -> NativeAudioSource {
        self.audio_source.clone()
    }

    /// Põe a captura de vídeo nova no lugar e devolve a antiga (para parar fora do lock).
    pub fn swap_capture(&mut self, capture: Capture) -> Capture {
        std::mem::replace(&mut self.capture, capture)
    }

    /// Põe a captura de áudio nova (ou nenhuma) e devolve a antiga.
    pub fn swap_audio(&mut self, audio: Option<AudioCapture>) -> Option<AudioCapture> {
        std::mem::replace(&mut self.audio, audio)
    }

    /// A camada 360p está ligada?
    pub fn low_layer(&self) -> bool {
        self.low.load(Ordering::SeqCst)
    }

    /// Liga ou desliga a camada 360p (rid "b") sem renegociar.
    pub fn set_low_layer(&self, enabled: bool) -> Result<()> {
        let mut p = self.video_sender.parameters();
        if !set_active(&mut p, "b", enabled) {
            return Err(anyhow!("sem a camada 360p"));
        }
        self.video_sender.set_parameters(p).map_err(|e| anyhow!("{e:?}"))?;
        self.low.store(enabled, Ordering::SeqCst);
        Ok(())
    }

    /// Para a captura e fecha a conexão (sem avisar o backend), fora das
    /// threads do tokio: parar a captura espera a thread dela.
    pub fn close(mut self) {
        self.monitor.abort();
        self.live_preview.abort();
        tokio::task::spawn_blocking(move || {
            if let Some(mut a) = self.audio.take() {
                a.stop();
            }
            self.capture.stop();
            self.pc.close();
        });
    }
}

/// Começa a captura de áudio do plano na fonte dada, fora do runtime. Devolve a
/// captura (None: sem áudio) e o aviso, se não deu para capturar.
pub async fn start_audio(plan: Plan, source: NativeAudioSource) -> (Option<AudioCapture>, Option<String>) {
    match tokio::task::spawn_blocking(move || audio::start(&plan, source)).await {
        Ok(Ok(cap)) => (cap, None),
        Ok(Err(e)) => {
            log::warn!("áudio: {e}");
            (None, Some(format!("Transmitindo sem áudio: {e}.")))
        }
        Err(e) => (None, Some(format!("Transmitindo sem áudio: {e}."))),
    }
}

/// A cada 1 s: confere se a fonte acabou; números (evento `stats`); a foto pequena para a sala
/// (stream_preview_send): a primeira logo, depois a cada ~60 s.
fn spawn_monitor(
    app: AppHandle,
    link: Arc<Link>,
    pc: PeerConnection,
    shared: Arc<capture::Shared>,
    low: Arc<AtomicBool>,
    on_source_gone: Box<dyn FnOnce() + Send>,
) -> JoinHandle<()> {
    tokio::spawn(async move {
        let t0 = Instant::now();
        let mut tick = tokio::time::interval(Duration::from_secs(1));
        tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        let mut prev: Option<stats::Sample> = None;
        let mut ticks: u64 = 0;
        let mut room_sent: Option<(Arc<PreviewFrame>, Instant)> = None;
        loop {
            tick.tick().await;
            // A fonte acabou (a troca de tela limpa o sinal): encerra a transmissão.
            if shared.source_gone.load(Ordering::SeqCst) {
                on_source_gone();
                return;
            }
            if let Ok(list) = pc.get_stats().await {
                let cur = stats::sample(&list, t0.elapsed().as_secs_f64(), shared.counters());
                if let Some(p) = &prev {
                    let r = stats::rates(p, &cur, low.load(Ordering::SeqCst));
                    ticks += 1;
                    if ticks % 10 == 0 {
                        log::info!(
                            "vídeo: {} ({}) {}x{} {:.0} fps, {:.0} kbps, perdidos {:.1}/s, encode {:.1} ms, captura {:.1} ms, limite {}",
                            r.codec, r.encoder, r.width, r.height, r.fps, r.high_kbps, r.dropped_fps, r.encode_ms, r.capture_ms, r.limitation
                        );
                    }
                    let _ = app.emit("stats", r);
                }
                prev = Some(cur);
            }

            let latest = shared.preview.lock().unwrap().clone();
            let Some(frame) = latest else { continue };
            let due = match &room_sent {
                None => true,
                Some((f, at)) => !Arc::ptr_eq(f, &frame) && at.elapsed() >= ROOM_PREVIEW_EVERY,
            };
            if !due {
                continue;
            }
            let f = frame.clone();
            let Ok(url) = tokio::task::spawn_blocking(move || preview::room_preview(&f)).await else { continue };
            room_sent = Some((frame, Instant::now()));
            match url {
                Some(u) => {
                    link.send(Envelope::new("stream_preview_send", json!({ "image": u })));
                }
                None => log::warn!("prévia da sala passou do limite; pulando"),
            }
        }
    })
}

/// Intervalo mínimo entre os quadros da prévia ao vivo (~15 fps; é só a janela do app).
const LIVE_FRAME: Duration = Duration::from_millis(66);

/// Prévia em tempo real para a janela do app: enquanto houver um canal
/// (`LiveSink`), a captura guarda todo quadro e cada quadro novo vai em JPEG cru.
/// Sem canal, a captura volta a guardar um por segundo (só para a sala).
fn spawn_live_preview(shared: Arc<capture::Shared>, sink: Arc<preview::LiveSink>) -> JoinHandle<()> {
    tokio::spawn(async move {
        let mut last_seq = u64::MAX;
        loop {
            let channel = sink.lock().unwrap().clone();
            shared.live.store(channel.is_some(), Ordering::Relaxed);
            let Some(channel) = channel else {
                tokio::time::sleep(Duration::from_millis(200)).await;
                continue;
            };
            let started = Instant::now();
            let seq = shared.preview_seq.load(Ordering::SeqCst);
            let frame = shared.preview.lock().unwrap().clone();
            if let (true, Some(frame)) = (seq != last_seq, frame) {
                last_seq = seq;
                // Codifica fora do runtime; um quadro por vez (sem fila acumulando).
                if let Ok(Some(jpeg)) = tokio::task::spawn_blocking(move || preview::local_jpeg(&frame)).await {
                    let _ = channel.send(InvokeResponseBody::Raw(jpeg));
                }
            }
            tokio::time::sleep(LIVE_FRAME.saturating_sub(started.elapsed()).max(Duration::from_millis(5))).await;
        }
    })
}

#[cfg(test)]
mod tests {
    use super::{encoding, opus_stereo, set_active};
    use libwebrtc::rtp_parameters::RtpParameters;

    #[test]
    fn liga_e_desliga_a_camada_360p() {
        let mut p = RtpParameters::default();
        p.encodings = vec![encoding("a", 2_000_000, 1.0, true), encoding("b", 600_000, 2.0, false)];
        assert!(set_active(&mut p, "b", true));
        assert!(p.encodings[0].active && p.encodings[1].active);
        assert!(set_active(&mut p, "b", false));
        assert!(p.encodings[0].active && !p.encodings[1].active);
        assert!(!set_active(&mut p, "c", true));
    }

    #[test]
    fn opus_vira_estereo() {
        let sdp = "v=0\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 minptime=10;useinbandfec=1;stereo=0\r\na=rtpmap:96 VP8/90000\r\n";
        let out = opus_stereo(sdp);
        assert!(out.contains("a=fmtp:111 minptime=10;useinbandfec=1;stereo=1;sprop-stereo=1;maxaveragebitrate=128000\r\n"), "{out}");
        assert!(out.contains("a=rtpmap:96 VP8/90000"));
        assert_eq!(opus_stereo("v=0\r\n"), "v=0\r\n");
        let sem_fmtp = opus_stereo("v=0\r\na=rtpmap:111 opus/48000/2\r\n");
        assert_eq!(sem_fmtp, "v=0\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 stereo=1;sprop-stereo=1;maxaveragebitrate=128000\r\n");
    }
}

#[cfg(test)]
mod transceiver {
    use super::*;
    use libwebrtc::peer_connection_factory::RtcConfiguration;

    /// Os encodings de cada modo têm de ser aceitos pelo add_transceiver (simulcast 720p/360p).
    #[test]
    fn encodings_dos_modos_sao_aceitos() {
        let rt = tokio::runtime::Runtime::new().unwrap();
        let _rt = rt.enter();
        let factory = PeerConnectionFactory::default();
        for mode in [ContentMode::Motion, ContentMode::Text] {
            let m = mode.params();
            let pc = factory.create_peer_connection(RtcConfiguration::default()).unwrap();
            let video = NativeVideoSource::new(VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, m.screencast);
            let track = factory.create_video_track("t", video);
            let tr = pc.add_transceiver(
                MediaStreamTrack::Video(track),
                RtpTransceiverInit {
                    direction: RtpTransceiverDirection::SendOnly,
                    stream_ids: vec!["s".into()],
                    send_encodings: vec![encoding("a", m.high_bps, 1.0, true), encoding("b", m.low_bps, 2.0, true)],
                },
            );
            assert!(tr.is_ok(), "{mode:?}: {:?}", tr.err());
            let tr = tr.unwrap();
            let mut p = tr.sender().parameters();
            mode.apply(&mut p);
            assert!(tr.sender().set_parameters(p).is_ok(), "{mode:?}: set_parameters com a preferência do modo");
            pc.close();
        }
    }
}
