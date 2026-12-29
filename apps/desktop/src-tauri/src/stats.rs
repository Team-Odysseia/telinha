//! Números da transmissão para os gráficos do app (bitrate e frames perdidos).
use libwebrtc::stats::{QualityLimitationReason, RtcStats};
use serde::Serialize;

/// Contadores acumulados lidos do getStats num instante.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Sample {
    /// Segundos desde um marco qualquer (só a diferença importa).
    pub at: f64,
    pub high_bytes: u64,
    pub high_frames: u64,
    pub low_bytes: u64,
    /// Quadros entregues pela captura ao WebRTC.
    pub source_frames: u64,
    /// Quadros que a captura deixou de pegar por atraso (contados no laço).
    pub late_frames: u64,
    pub limitation: QualityLimitationReason,
    /// Codec da camada 720p ("VP8", "H264"...).
    pub codec: String,
    /// Implementação do encoder (ex.: "libvpx", "VideoToolbox").
    pub encoder: String,
    pub width: u32,
    pub height: u32,
    /// Segundos gastos codificando a camada 720p (acumulado).
    pub encode_secs: f64,
    /// Microssegundos gastos no callback da captura (acumulado).
    pub capture_busy_us: u64,
    /// Quadros que passaram pelo callback da captura (acumulado).
    pub captured: u64,
}

/// Contadores da captura (em `capture::Shared`) lidos junto com o getStats.
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct CaptureCounters {
    pub late: u64,
    pub busy_us: u64,
    pub frames: u64,
}

/// Evento `stats` (a cada 1 s enquanto transmite).
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StreamStats {
    pub high_kbps: f64,
    /// None quando a camada 360p está desligada.
    pub low_kbps: Option<f64>,
    pub fps: f64,
    pub dropped_fps: f64,
    /// "none" | "cpu" | "bandwidth" | "other"
    pub limitation: &'static str,
    pub codec: String,
    pub encoder: String,
    pub width: u32,
    pub height: u32,
    /// Tempo médio de encode por quadro no intervalo (ms).
    pub encode_ms: f64,
    /// Tempo médio da captura (conversão e redução) por quadro no intervalo (ms).
    pub capture_ms: f64,
}

fn limitation_name(r: QualityLimitationReason) -> &'static str {
    match r {
        QualityLimitationReason::None => "none",
        QualityLimitationReason::Cpu => "cpu",
        QualityLimitationReason::Bandwidth => "bandwidth",
        QualityLimitationReason::Other => "other",
    }
}

/// Monta a amostra a partir do getStats (vídeo: rid "a" = 720p, "b" = 360p).
pub fn sample(stats: &[RtcStats], at: f64, cap: CaptureCounters) -> Sample {
    let mut s = Sample { at, late_frames: cap.late, capture_busy_us: cap.busy_us, captured: cap.frames, ..Default::default() };
    let mut codec_id = String::new();
    for st in stats {
        match st {
            RtcStats::OutboundRtp(o) if o.stream.kind == "video" => match o.outbound.rid.as_str() {
                "b" => s.low_bytes += o.sent.bytes_sent,
                _ => {
                    s.high_bytes += o.sent.bytes_sent;
                    s.high_frames += o.outbound.frames_encoded as u64;
                    s.limitation = o.outbound.quality_limitation_reason;
                    s.encoder = o.outbound.encoder_implementation.clone();
                    s.width = o.outbound.frame_width;
                    s.height = o.outbound.frame_height;
                    s.encode_secs += o.outbound.total_encode_time;
                    codec_id = o.stream.codec_id.clone();
                }
            },
            RtcStats::MediaSource(m) if m.source.kind == "video" => s.source_frames += m.video.frames as u64,
            _ => {}
        }
    }
    if !codec_id.is_empty() {
        s.codec = stats
            .iter()
            .find_map(|st| match st {
                RtcStats::Codec(c) if c.rtc.id == codec_id => {
                    Some(c.codec.mime_type.split_once('/').map_or(c.codec.mime_type.as_str(), |(_, n)| n).to_string())
                }
                _ => None,
            })
            .unwrap_or_default();
    }
    s
}

/// Taxas por segundo entre duas amostras. Contadores que voltaram (reinício) contam como zero.
pub fn rates(prev: &Sample, cur: &Sample, low_on: bool) -> StreamStats {
    let dt = cur.at - prev.at;
    if dt <= 0.0 {
        return StreamStats {
            high_kbps: 0.0,
            low_kbps: low_on.then_some(0.0),
            fps: 0.0,
            dropped_fps: 0.0,
            limitation: limitation_name(cur.limitation),
            codec: cur.codec.clone(),
            encoder: cur.encoder.clone(),
            width: cur.width,
            height: cur.height,
            encode_ms: 0.0,
            capture_ms: 0.0,
        };
    }
    let per_s = |a: u64, b: u64| b.saturating_sub(a) as f64 / dt;
    let kbps = |a: u64, b: u64| per_s(a, b) * 8.0 / 1000.0;
    let encoded = cur.high_frames.saturating_sub(prev.high_frames);
    let produced = cur.source_frames.saturating_sub(prev.source_frames);
    let dropped = produced.saturating_sub(encoded) as f64 / dt + per_s(prev.late_frames, cur.late_frames);
    StreamStats {
        high_kbps: kbps(prev.high_bytes, cur.high_bytes),
        low_kbps: low_on.then(|| kbps(prev.low_bytes, cur.low_bytes)),
        fps: encoded as f64 / dt,
        dropped_fps: dropped,
        limitation: limitation_name(cur.limitation),
        codec: cur.codec.clone(),
        encoder: cur.encoder.clone(),
        width: cur.width,
        height: cur.height,
        encode_ms: if encoded > 0 { (cur.encode_secs - prev.encode_secs).max(0.0) * 1000.0 / encoded as f64 } else { 0.0 },
        capture_ms: match cur.captured.saturating_sub(prev.captured) {
            0 => 0.0,
            n => cur.capture_busy_us.saturating_sub(prev.capture_busy_us) as f64 / 1000.0 / n as f64,
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use libwebrtc::stats::{CodecStats, MediaSourceStats, OutboundRtpStats};

    fn s(at: f64, hb: u64, hf: u64, lb: u64, src: u64, late: u64) -> Sample {
        Sample { at, high_bytes: hb, high_frames: hf, low_bytes: lb, source_frames: src, late_frames: late, ..Default::default() }
    }

    fn cap(late: u64) -> CaptureCounters {
        CaptureCounters { late, ..Default::default() }
    }

    #[test]
    fn le_codec_encoder_e_tamanho_da_camada_720p() {
        let mut vp8 = CodecStats::default();
        vp8.rtc.id = "COT01_96".into();
        vp8.codec.mime_type = "video/VP8".into();
        let mut h264 = CodecStats::default();
        h264.rtc.id = "COT01_102".into();
        h264.codec.mime_type = "video/H264".into();
        let mut a = OutboundRtpStats::default();
        a.stream.kind = "video".into();
        a.stream.codec_id = "COT01_96".into();
        a.outbound.rid = "a".into();
        a.outbound.encoder_implementation = "libvpx".into();
        a.outbound.frame_width = 1280;
        a.outbound.frame_height = 720;
        a.outbound.total_encode_time = 1.5;
        let mut b = OutboundRtpStats::default();
        b.stream.kind = "video".into();
        b.stream.codec_id = "COT01_102".into();
        b.outbound.rid = "b".into();
        b.outbound.frame_width = 640;
        // O codec pode vir antes ou depois do outbound na lista.
        let list = vec![RtcStats::Codec(h264), RtcStats::OutboundRtp(a), RtcStats::OutboundRtp(b), RtcStats::Codec(vp8)];
        let got = sample(&list, 1.0, CaptureCounters { late: 0, busy_us: 9000, frames: 3 });
        assert_eq!(got.codec, "VP8");
        assert_eq!(got.encoder, "libvpx");
        assert_eq!((got.width, got.height), (1280, 720));
        assert_eq!(got.encode_secs, 1.5);
        assert_eq!((got.capture_busy_us, got.captured), (9000, 3));
    }

    #[test]
    fn medias_de_encode_e_captura_no_intervalo() {
        let mut a = s(0.0, 0, 100, 0, 100, 0);
        a.encode_secs = 1.0;
        a.capture_busy_us = 1_000_000;
        a.captured = 100;
        let mut b = s(1.0, 0, 130, 0, 130, 0);
        b.encode_secs = 1.3;
        b.capture_busy_us = 1_240_000;
        b.captured = 130;
        b.codec = "VP8".into();
        b.encoder = "libvpx".into();
        b.width = 1280;
        b.height = 720;
        let r = rates(&a, &b, false);
        // 0,3 s de encode em 30 quadros = 10 ms; 240 ms de captura em 30 quadros = 8 ms.
        assert!((r.encode_ms - 10.0).abs() < 1e-9, "{}", r.encode_ms);
        assert!((r.capture_ms - 8.0).abs() < 1e-9, "{}", r.capture_ms);
        assert_eq!((r.codec.as_str(), r.encoder.as_str(), r.width, r.height), ("VP8", "libvpx", 1280, 720));
        // Sem quadros no intervalo, as médias são zero (nada de NaN).
        let r = rates(&b, &b.clone(), false);
        assert_eq!((r.encode_ms, r.capture_ms), (0.0, 0.0));
        let mut c = b.clone();
        c.at = 2.0;
        let r = rates(&b, &c, false);
        assert_eq!((r.encode_ms, r.capture_ms), (0.0, 0.0));
    }

    #[test]
    fn taxas_por_segundo() {
        let a = s(10.0, 1_000_000, 300, 50_000, 300, 2);
        let b = s(11.0, 1_250_000, 328, 125_000, 330, 3);
        let r = rates(&a, &b, true);
        assert_eq!(r.high_kbps, 2000.0);
        assert_eq!(r.low_kbps, Some(600.0));
        assert_eq!(r.fps, 28.0);
        // 30 da fonte − 28 codificados + 1 atrasado na captura.
        assert_eq!(r.dropped_fps, 3.0);
        assert_eq!(r.limitation, "none");

        // Intervalo de 2 s divide tudo.
        let c = s(13.0, 1_750_000, 388, 125_000, 390, 3);
        let r = rates(&b, &c, false);
        assert_eq!(r.high_kbps, 2000.0);
        assert_eq!(r.low_kbps, None);
        assert_eq!(r.fps, 30.0);
        assert_eq!(r.dropped_fps, 0.0);
    }

    #[test]
    fn nunca_negativo() {
        // Codificou mais do que a fonte mandou (quadros repetidos) e contadores que voltaram.
        let a = s(0.0, 500, 10, 0, 20, 5);
        let b = s(1.0, 100, 40, 0, 30, 0);
        let r = rates(&a, &b, true);
        assert_eq!(r.high_kbps, 0.0);
        assert_eq!(r.dropped_fps, 0.0);
        assert_eq!(r.fps, 30.0);
        let r = rates(&b, &b, true);
        assert_eq!((r.high_kbps, r.low_kbps, r.fps), (0.0, Some(0.0), 0.0));
    }

    #[test]
    fn le_o_getstats() {
        let mut a = OutboundRtpStats::default();
        a.stream.kind = "video".into();
        a.outbound.rid = "a".into();
        a.sent.bytes_sent = 1000;
        a.outbound.frames_encoded = 30;
        a.outbound.quality_limitation_reason = QualityLimitationReason::Cpu;
        let mut b = OutboundRtpStats::default();
        b.stream.kind = "video".into();
        b.outbound.rid = "b".into();
        b.sent.bytes_sent = 400;
        b.outbound.frames_encoded = 30;
        let mut audio = OutboundRtpStats::default();
        audio.stream.kind = "audio".into();
        audio.sent.bytes_sent = 99_999;
        let mut src = MediaSourceStats::default();
        src.source.kind = "video".into();
        src.video.frames = 31;
        let list = vec![RtcStats::OutboundRtp(a), RtcStats::OutboundRtp(b), RtcStats::OutboundRtp(audio), RtcStats::MediaSource(src)];
        let got = sample(&list, 5.0, cap(2));
        assert_eq!(got, Sample { at: 5.0, high_bytes: 1000, high_frames: 30, low_bytes: 400, source_frames: 31, late_frames: 2, limitation: QualityLimitationReason::Cpu, ..Default::default() });
        assert_eq!(rates(&Sample::default(), &got, false).limitation, "cpu");
    }

    #[test]
    fn serializa_em_camel_case() {
        let r = rates(&s(0.0, 0, 0, 0, 0, 0), &s(1.0, 125, 1, 0, 1, 0), false);
        let v = serde_json::to_value(&r).unwrap();
        assert_eq!(
            v,
            serde_json::json!({"highKbps": 1.0, "lowKbps": null, "fps": 1.0, "droppedFps": 0.0, "limitation": "none",
                "codec": "", "encoder": "", "width": 0, "height": 0, "encodeMs": 0.0, "captureMs": 0.0})
        );
    }
}
