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
pub fn sample(stats: &[RtcStats], at: f64, late_frames: u64) -> Sample {
    let mut s = Sample { at, late_frames, ..Default::default() };
    for st in stats {
        match st {
            RtcStats::OutboundRtp(o) if o.stream.kind == "video" => match o.outbound.rid.as_str() {
                "b" => s.low_bytes += o.sent.bytes_sent,
                _ => {
                    s.high_bytes += o.sent.bytes_sent;
                    s.high_frames += o.outbound.frames_encoded as u64;
                    s.limitation = o.outbound.quality_limitation_reason;
                }
            },
            RtcStats::MediaSource(m) if m.source.kind == "video" => s.source_frames += m.video.frames as u64,
            _ => {}
        }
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
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use libwebrtc::stats::{MediaSourceStats, OutboundRtpStats};

    fn s(at: f64, hb: u64, hf: u64, lb: u64, src: u64, late: u64) -> Sample {
        Sample { at, high_bytes: hb, high_frames: hf, low_bytes: lb, source_frames: src, late_frames: late, limitation: QualityLimitationReason::None }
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
        let got = sample(&list, 5.0, 2);
        assert_eq!(got, Sample { at: 5.0, high_bytes: 1000, high_frames: 30, low_bytes: 400, source_frames: 31, late_frames: 2, limitation: QualityLimitationReason::Cpu });
        assert_eq!(rates(&Sample::default(), &got, false).limitation, "cpu");
    }

    #[test]
    fn serializa_em_camel_case() {
        let r = rates(&s(0.0, 0, 0, 0, 0, 0), &s(1.0, 125, 1, 0, 1, 0), false);
        let v = serde_json::to_value(&r).unwrap();
        assert_eq!(v, serde_json::json!({"highKbps": 1.0, "lowKbps": null, "fps": 1.0, "droppedFps": 0.0, "limitation": "none"}));
    }
}
