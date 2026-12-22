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
use libwebrtc::video_source::native::NativeVideoSource;
use serde_json::json;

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

/// Transmissão em andamento.
pub struct Publisher {
    pc: PeerConnection,
    capture: Capture,
}

impl Publisher {
    /// Captura a fonte, negocia com o backend e espera conectar.
    /// `lobby_code`: sala em que transmitir. `on_fail` é chamado se a conexão
    /// de vídeo cair depois de conectada.
    pub async fn start(
        factory: &PeerConnectionFactory,
        link: &Link,
        source_id: &str,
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

        let offer = pc.create_offer(OfferOptions::default()).await?;
        let sdp = offer.to_string();
        pc.set_local_description(offer).await?;
        let mid = tr.mid().context("sem mid de vídeo")?;
        let ans = link
            .request(Envelope::new("stream_start", json!({"offer": sdp, "videoMid": mid, "lobbyCode": lobby_code})), "stream_answer")
            .await?;
        let answer = ans.get("answer").and_then(|a| a.as_str()).context("stream_answer sem SDP")?;
        pc.set_remote_description(SessionDescription::parse(answer, SdpType::Answer).map_err(|e| anyhow!("{e:?}"))?)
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
        Ok(Self { pc, capture })
    }

    /// Para a captura e fecha a conexão (sem avisar o backend), fora das
    /// threads do tokio: parar a captura espera a thread dela.
    pub fn close(mut self) {
        tokio::task::spawn_blocking(move || {
            self.capture.stop();
            self.pc.close();
        });
    }
}
