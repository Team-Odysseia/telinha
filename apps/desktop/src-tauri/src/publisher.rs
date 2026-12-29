//! Publica o vídeo na Cloudflare (via backend) em simulcast 720p/360p.
use std::time::Duration;

use anyhow::{Context, Result, anyhow};
use libwebrtc::peer_connection::{OfferOptions, PeerConnection, PeerConnectionState};
use libwebrtc::peer_connection_factory::{IceServer, PeerConnectionFactory, RtcConfiguration, native::PeerConnectionFactoryExt};
use libwebrtc::prelude::*;
use libwebrtc::rtp_parameters::{Priority, RtpEncodingParameters};
use libwebrtc::rtp_transceiver::{RtpTransceiverDirection, RtpTransceiverInit};
use libwebrtc::session_description::{SdpType, SessionDescription};
use libwebrtc::video_source::VideoResolution;
use libwebrtc::audio_source::AudioSourceOptions;
use libwebrtc::audio_source::native::NativeAudioSource;
use libwebrtc::video_source::native::NativeVideoSource;
use serde_json::json;

use crate::audio::{self, AudioCapture, Plan};
use crate::capture::{self, Capture, MAX_H, MAX_W};
use crate::client::Link;
use crate::protocol::{self, Envelope};

fn encoding(rid: &str, bitrate: u64, scale: f64) -> RtpEncodingParameters {
    RtpEncodingParameters {
        active: true,
        max_bitrate: Some(bitrate),
        max_framerate: Some(30.0),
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

/// Transmissão em andamento.
pub struct Publisher {
    pc: PeerConnection,
    capture: Capture,
    audio: Option<AudioCapture>,
    /// Aviso quando o áudio pedido não pôde ser capturado (o vídeo segue).
    pub audio_warning: Option<String>,
}

impl Publisher {
    /// Captura a fonte, negocia com o backend e espera conectar.
    /// `lobby_code`: sala em que transmitir. `on_fail` é chamado se a conexão
    /// de vídeo cair depois de conectada.
    pub async fn start(
        factory: &PeerConnectionFactory,
        link: &Link,
        source_id: &str,
        audio_plan: Plan,
        lobby_code: &str,
        on_fail: impl FnOnce() + Send + 'static,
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

        let video = NativeVideoSource::new(VideoResolution { width: MAX_W as u32, height: MAX_H as u32 }, true);
        let track = factory.create_video_track("telinha-video", video.clone());
        let tr = pc.add_transceiver(
            MediaStreamTrack::Video(track),
            RtpTransceiverInit {
                direction: RtpTransceiverDirection::SendOnly,
                stream_ids: vec!["telinha".into()],
                send_encodings: vec![encoding("a", 2_000_000, 1.0), encoding("b", 600_000, 2.0)],
            },
        )?;
        let (state_tx, mut state_rx) = tokio::sync::mpsc::unbounded_channel();
        pc.on_connection_state_change(Some(Box::new(move |s| {
            let _ = state_tx.send(s);
        })));

        let src = source_id.to_string();
        let capture = tokio::task::spawn_blocking(move || capture::start(&src, video)).await??;

        // Áudio: começa a capturar antes de negociar; se falhar, segue só com vídeo.
        let mut audio_warning = None;
        let mut audio_mid = None;
        let mut audio_capture = None;
        if audio_plan != Plan::None {
            let source = NativeAudioSource::new(AudioSourceOptions::default(), audio::convert::RATE, audio::convert::CHANNELS as u32, 0);
            let s = source.clone();
            match tokio::task::spawn_blocking(move || audio::start(&audio_plan, s)).await? {
                Ok(Some(cap)) => {
                    let track = factory.create_audio_track("telinha-audio", source);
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
                    audio_mid = Some(at);
                    audio_capture = Some(cap);
                }
                Ok(None) => {}
                Err(e) => {
                    log::warn!("áudio: {e}");
                    audio_warning = Some(format!("Transmitindo sem áudio: {e}."));
                }
            }
        }

        let offer = pc.create_offer(OfferOptions::default()).await?;
        let sdp = offer.to_string();
        pc.set_local_description(offer).await?;
        let mid = tr.mid().context("sem mid de vídeo")?;
        let mut start = json!({"offer": sdp, "videoMid": mid, "lobbyCode": lobby_code});
        if let Some(at) = &audio_mid {
            start["audioMid"] = json!(at.mid().context("sem mid de áudio")?);
        }
        let ans = link.request(Envelope::new("stream_start", start), "stream_answer").await?;
        let answer = ans.get("answer").and_then(|a| a.as_str()).context("stream_answer sem SDP")?;
        let answer = if audio_mid.is_some() { opus_stereo(answer) } else { answer.to_string() };
        pc.set_remote_description(SessionDescription::parse(&answer, SdpType::Answer).map_err(|e| anyhow!("{e:?}"))?)
            .await?;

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
        Ok(Self { pc, capture, audio: audio_capture, audio_warning })
    }

    /// Para a captura e fecha a conexão (sem avisar o backend), fora das
    /// threads do tokio: parar a captura espera a thread dela.
    pub fn close(mut self) {
        tokio::task::spawn_blocking(move || {
            if let Some(mut a) = self.audio.take() {
                a.stop();
            }
            self.capture.stop();
            self.pc.close();
        });
    }
}

#[cfg(test)]
mod tests {
    use super::opus_stereo;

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
