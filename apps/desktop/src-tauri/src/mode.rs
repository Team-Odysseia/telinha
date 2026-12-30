//! Modo de conteúdo da transmissão: "Movimento" (filme, jogo) segura os 30 fps e
//! baixa a resolução quando falta CPU ou banda; "Texto" (código, slides) segura a
//! nitidez e deixa o FPS cair.
use libwebrtc::rtp_parameters::{DegradationPreference, RtpParameters};
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ContentMode {
    #[default]
    Motion,
    Text,
}

/// Como transmitir em cada modo.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ModeParams {
    /// Marca a fonte como tela (o WebRTC prioriza nitidez e aceita derrubar quadros).
    pub screencast: bool,
    pub degradation: DegradationPreference,
    /// Teto da camada 720p (rid "a"), em bps. É teto: com a tela parada o encoder gasta bem menos.
    pub high_bps: u64,
    /// Teto da camada 360p (rid "b").
    pub low_bps: u64,
}

impl ContentMode {
    pub fn params(self) -> ModeParams {
        match self {
            Self::Motion => ModeParams {
                screencast: false,
                degradation: DegradationPreference::MaintainFramerate,
                high_bps: 3_500_000,
                low_bps: 800_000,
            },
            Self::Text => ModeParams {
                screencast: true,
                degradation: DegradationPreference::MaintainResolution,
                high_bps: 2_500_000,
                low_bps: 600_000,
            },
        }
    }

    /// Põe a preferência e os tetos do modo nos parâmetros do sender de vídeo.
    pub fn apply(self, p: &mut RtpParameters) {
        let m = self.params();
        p.set_degradation_preference(m.degradation);
        for e in &mut p.encodings {
            e.max_bitrate = Some(if e.rid == "b" { m.low_bps } else { m.high_bps });
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::publisher::encoding;

    #[test]
    fn movimento_segura_o_fps_com_mais_bitrate() {
        let p = ContentMode::Motion.params();
        assert!(!p.screencast);
        assert_eq!(p.degradation, DegradationPreference::MaintainFramerate);
        assert_eq!((p.high_bps, p.low_bps), (3_500_000, 800_000));
    }

    #[test]
    fn texto_segura_a_nitidez() {
        let p = ContentMode::Text.params();
        assert!(p.screencast);
        assert_eq!(p.degradation, DegradationPreference::MaintainResolution);
        assert_eq!((p.high_bps, p.low_bps), (2_500_000, 600_000));
    }

    #[test]
    fn aplica_nos_parametros_do_sender_sem_mexer_no_resto() {
        let mut p = RtpParameters::default();
        p.encodings = vec![encoding("a", 1, 1.0, true), encoding("b", 1, 2.0, false)];
        ContentMode::Motion.apply(&mut p);
        assert_eq!(p.degradation_preference(), Some(DegradationPreference::MaintainFramerate));
        assert_eq!(p.encodings[0].max_bitrate, Some(3_500_000));
        assert_eq!(p.encodings[1].max_bitrate, Some(800_000));
        // Ligada/desligada e escala ficam como estavam.
        assert!(p.encodings[0].active && !p.encodings[1].active);
        assert_eq!(p.encodings[1].scale_resolution_down_by, Some(2.0));
        ContentMode::Text.apply(&mut p);
        assert_eq!(p.degradation_preference(), Some(DegradationPreference::MaintainResolution));
        assert_eq!(p.encodings[0].max_bitrate, Some(2_500_000));
    }

    #[test]
    fn serializa_em_minusculas() {
        assert_eq!(serde_json::to_value(ContentMode::Motion).unwrap(), "motion");
        assert_eq!(serde_json::from_value::<ContentMode>("text".into()).unwrap(), ContentMode::Text);
        assert_eq!(ContentMode::default(), ContentMode::Motion);
    }
}

#[cfg(test)]
mod spike {
    /// Lista os encoders que este build oferece (rodar com --ignored --nocapture).
    #[test]
    #[ignore]
    fn lista_encoders() {
        use libwebrtc::peer_connection_factory::PeerConnectionFactory;
        use libwebrtc::rtp_sender::VideoEncoderBackend;
        let f = PeerConnectionFactory::default();
        for b in VideoEncoderBackend::list_available() {
            eprintln!("{b:?}: {:?}", f.video_encoder_codecs(b));
        }
        let caps = f.get_rtp_sender_capabilities(libwebrtc::MediaType::Video);
        eprintln!("sender: {:?}", caps.codecs.iter().map(|c| c.mime_type.clone()).collect::<Vec<_>>());
    }
}
