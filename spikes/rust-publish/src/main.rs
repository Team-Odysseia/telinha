//! Spike descartável: publica a tela (DesktopCapturer do libwebrtc) em 720p
//! com simulcast na Cloudflare, pelo protocolo do Telinha (DEV_BROWSER_PUBLISH).
//! Uso: cargo run -- [synthetic]   (servidor local em :8080)
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use anyhow::{Context, Result, anyhow};
use base64::Engine;
use futures_util::{SinkExt, StreamExt};
use libwebrtc::desktop_capturer::{DesktopCaptureSourceType, DesktopCapturer, DesktopCapturerOptions};
use libwebrtc::native::yuv_helper;
use libwebrtc::peer_connection::{IceGatheringState, OfferOptions, PeerConnectionState};
use libwebrtc::peer_connection_factory::{IceServer, PeerConnectionFactory, RtcConfiguration, native::PeerConnectionFactoryExt};
use libwebrtc::prelude::*;
use libwebrtc::rtp_parameters::RtpEncodingParameters;
use libwebrtc::rtp_transceiver::{RtpTransceiverDirection, RtpTransceiverInit};
use libwebrtc::session_description::{SdpType, SessionDescription};
use libwebrtc::video_frame::{I420Buffer, VideoFrame, VideoRotation};
use libwebrtc::video_source::native::NativeVideoSource;
use libwebrtc::video_source::VideoResolution;
use serde_json::{Value, json};
use tokio_tungstenite::tungstenite::Message;

const W: u32 = 1280;
const H: u32 = 720;

fn enc(rid: &str, bitrate: u64, scale: f64) -> RtpEncodingParameters {
    RtpEncodingParameters {
        active: true,
        max_bitrate: Some(bitrate),
        max_framerate: Some(30.0),
        priority: libwebrtc::rtp_parameters::Priority::Low,
        rid: rid.to_string(),
        scale_resolution_down_by: Some(scale),
        scalability_mode: None,
        has_ssrc: false,
        ssrc: 0,
    }
}

#[tokio::main]
async fn main() -> Result<()> {
    let synthetic = std::env::args().any(|a| a == "synthetic");
    let http = reqwest::Client::new();
    let mut tok = [0u8; 32];
    rand::fill(&mut tok);
    let token = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(tok);
    let res: Value = http
        .post("http://localhost:8080/api/lobbies")
        .json(&json!({"name": "Spike Rust", "nickname": "rust", "deviceToken": token}))
        .send()
        .await?
        .json()
        .await?;
    let code = res["code"].as_str().context("sem código")?.to_string();
    println!("SALA http://localhost:5173/l/{code}");

    let (ws, _) = tokio_tungstenite::connect_async("ws://localhost:8080/ws").await?;
    let (mut tx, mut rx) = ws.split();
    let send = |t: &str, p: Value| Message::text(json!({"type": t, "payload": p}).to_string());
    tx.send(send("join", json!({"lobbyCode": code, "nickname": "rust", "deviceToken": token}))).await?;
    let (msg_tx, mut msgs) = tokio::sync::mpsc::unbounded_channel::<Value>();
    tokio::spawn(async move {
        while let Some(Ok(m)) = rx.next().await {
            if let Message::Text(t) = m {
                if let Ok(v) = serde_json::from_str::<Value>(&t) {
                    let _ = msg_tx.send(v);
                }
            }
        }
    });
    async fn wait(msgs: &mut tokio::sync::mpsc::UnboundedReceiver<Value>, typ: &str) -> Result<Value> {
        loop {
            let v = msgs.recv().await.ok_or_else(|| anyhow!("ws fechou"))?;
            if v["type"] == "error" {
                println!("erro do servidor: {v}");
            }
            if v["type"] == typ {
                return Ok(v["payload"].clone());
            }
        }
    }
    wait(&mut msgs, "room_state").await?;
    tx.send(send("ice_request", json!({}))).await?;
    let ice = wait(&mut msgs, "ice_servers").await?;
    let ice_servers = ice["iceServers"]
        .as_array()
        .unwrap()
        .iter()
        .map(|s| IceServer {
            urls: s["urls"].as_array().unwrap().iter().map(|u| u.as_str().unwrap().to_string()).collect(),
            username: s["username"].as_str().unwrap_or("").to_string(),
            password: s["credential"].as_str().unwrap_or("").to_string(),
        })
        .collect();

    let factory = PeerConnectionFactory::default();
    let mut cfg = RtcConfiguration::default();
    cfg.ice_servers = ice_servers;
    let pc = factory.create_peer_connection(cfg)?;
    let source = NativeVideoSource::new(VideoResolution { width: W, height: H }, true);
    let track = factory.create_video_track("screen", source.clone());
    let tr = pc.add_transceiver(
        MediaStreamTrack::Video(track),
        RtpTransceiverInit {
            direction: RtpTransceiverDirection::SendOnly,
            stream_ids: vec!["telinha".into()],
            send_encodings: vec![enc("a", 2_000_000, 1.0), enc("b", 600_000, 2.0)],
        },
    )?;

    let (gather_tx, mut gather_rx) = tokio::sync::mpsc::unbounded_channel();
    pc.on_ice_gathering_state_change(Some(Box::new(move |s| {
        let _ = gather_tx.send(s);
    })));
    let (conn_tx, mut conn_rx) = tokio::sync::mpsc::unbounded_channel();
    pc.on_connection_state_change(Some(Box::new(move |s| {
        let _ = conn_tx.send(s);
    })));

    let offer = pc.create_offer(OfferOptions::default()).await?;
    let offer_sdp = offer.to_string();
    pc.set_local_description(offer).await?;
    let _ = tokio::time::timeout(Duration::from_secs(3), async {
        while let Some(s) = gather_rx.recv().await {
            if s == IceGatheringState::Complete {
                break;
            }
        }
    })
    .await;
    // currentLocalDescription só existe após a resposta; a oferta sem candidatos
    // basta (a Cloudflare é ICE-lite e aprende o candidato do cliente).
    let local = pc.current_local_description().map(|d| d.to_string()).unwrap_or(offer_sdp);
    let mid = tr.mid().context("sem mid")?;
    println!("oferta: {} bytes, mid {mid}, simulcast: {}", local.len(), local.contains("a=simulcast"));
    tx.send(send("stream_start", json!({"offer": local, "videoMid": mid}))).await?;
    let ans = wait(&mut msgs, "stream_answer").await?;
    pc.set_remote_description(SessionDescription::parse(ans["answer"].as_str().unwrap(), SdpType::Answer)?)
        .await?;
    while let Some(s) = conn_rx.recv().await {
        println!("conexão: {s:?}");
        if s == PeerConnectionState::Connected {
            break;
        }
        if s == PeerConnectionState::Failed {
            return Err(anyhow!("falhou"));
        }
    }
    tx.send(send("stream_ready", json!({}))).await?;
    println!("TRANSMITINDO");

    // Quadros.
    let frames = Arc::new(Mutex::new(0u64));
    let start = Instant::now();
    if synthetic {
        let src = source.clone();
        let fr = frames.clone();
        std::thread::spawn(move || {
            let mut t = 0u32;
            loop {
                let mut buf = I420Buffer::new(W, H);
                let (y, u, v) = buf.data_mut();
                for (i, p) in y.iter_mut().enumerate() {
                    *p = ((i as u32 % W + t * 8) % 256) as u8;
                }
                u.fill((t % 256) as u8);
                v.fill(128);
                src.capture_frame(&VideoFrame::new(VideoRotation::VideoRotation0, buf));
                *fr.lock().unwrap() += 1;
                t += 1;
                std::thread::sleep(Duration::from_millis(33));
            }
        });
    } else {
        let src = source.clone();
        let fr = frames.clone();
        std::thread::spawn(move || {
            let mut opts = DesktopCapturerOptions::new(DesktopCaptureSourceType::Screen);
            opts.set_include_cursor(true);
            let mut cap = DesktopCapturer::new(opts).expect("capturer");
            let sources = cap.get_source_list();
            println!("fontes de tela: {:?}", sources.iter().map(|s| s.title()).collect::<Vec<_>>());
            let first = sources.into_iter().next();
            cap.start_capture(first, move |res| match res {
                Ok(f) => {
                    let (fw, fh) = (f.width(), f.height());
                    let mut full = I420Buffer::new(fw as u32, fh as u32);
                    let (sy, su, sv) = full.strides();
                    let (y, u, v) = full.data_mut();
                    yuv_helper::argb_to_i420(f.data(), f.stride(), y, sy, u, su, v, sv, fw, fh);
                    // Encaixa em 1280×720 mantendo a proporção.
                    let scale = (W as f64 / fw as f64).min(H as f64 / fh as f64).min(1.0);
                    let (tw, th) = (((fw as f64 * scale) as i32) & !1, ((fh as f64 * scale) as i32) & !1);
                    let scaled = full.scale(tw, th);
                    src.capture_frame(&VideoFrame::new(VideoRotation::VideoRotation0, scaled));
                    let mut n = fr.lock().unwrap();
                    *n += 1;
                    if *n == 1 {
                        println!("primeiro quadro: {fw}x{fh} → {tw}x{th}");
                    }
                }
                Err(e) => eprintln!("erro de captura: {e:?}"),
            });
            loop {
                cap.capture_frame();
                std::thread::sleep(Duration::from_millis(33));
            }
        });
    }

    let secs: u64 = std::env::var("SECS").ok().and_then(|s| s.parse().ok()).unwrap_or(60);
    while start.elapsed() < Duration::from_secs(secs) {
        tokio::time::sleep(Duration::from_secs(5)).await;
        let n = *frames.lock().unwrap();
        let mut out = String::new();
        for s in pc.get_stats().await.unwrap_or_default() {
            if let libwebrtc::stats::RtcStats::OutboundRtp(o) = s {
                out += &format!(
                    " [{} {}x{} {:.0}fps {}B {} {}]",
                    o.outbound.rid, o.outbound.frame_width, o.outbound.frame_height, o.outbound.frames_per_second,
                    o.sent.bytes_sent, o.outbound.encoder_implementation, format!("{:?}", o.outbound.quality_limitation_reason)
                );
            }
        }
        println!("{:>3}s quadros={n}{out}", start.elapsed().as_secs());
    }
    tx.send(send("stream_stop", json!({}))).await?;
    pc.close();
    Ok(())
}
