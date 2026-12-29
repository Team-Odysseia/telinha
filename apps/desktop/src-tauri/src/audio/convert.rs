//! Converte o áudio capturado (qualquer taxa, 1+ canais, f32 intercalado) em
//! blocos de 10 ms a 48 kHz estéreo i16, o formato que o NativeAudioSource
//! aceita sem fila. Reamostragem linear: suficiente para áudio de jogo/vídeo.

pub const RATE: u32 = 48_000;
pub const CHANNELS: usize = 2;
pub const BLOCK: usize = (RATE / 100) as usize; // quadros por bloco de 10 ms

pub struct Converter {
    in_rate: f64,
    pos: f64,
    prev: [f32; 2],
    pending: Vec<i16>,
}

impl Default for Converter {
    fn default() -> Self {
        Self { in_rate: RATE as f64, pos: 0.0, prev: [0.0; 2], pending: Vec::with_capacity(BLOCK * CHANNELS * 2) }
    }
}

fn to_i16(v: f32) -> i16 {
    (v.clamp(-1.0, 1.0) * i16::MAX as f32) as i16
}

impl Converter {
    /// Recebe `frames` quadros com `channels` canais a `rate` Hz e chama `emit`
    /// com cada bloco completo de 480 quadros estéreo (960 amostras).
    pub fn push(&mut self, data: &[f32], channels: usize, rate: f64, mut emit: impl FnMut(&[i16])) {
        if channels == 0 || rate <= 0.0 {
            return;
        }
        if (rate - self.in_rate).abs() > 0.5 {
            self.in_rate = rate;
            self.pos = 0.0;
        }
        let n = data.len() / channels;
        if n == 0 {
            return;
        }
        let frame = |i: isize, prev: [f32; 2]| -> [f32; 2] {
            if i < 0 {
                return prev;
            }
            let base = i as usize * channels;
            let l = data[base];
            let r = if channels > 1 { data[base + 1] } else { l };
            [l, r]
        };
        let step = self.in_rate / RATE as f64;
        loop {
            let i = self.pos.floor() as isize;
            if i + 1 > n as isize - 1 {
                break;
            }
            let frac = (self.pos - i as f64) as f32;
            let a = frame(i, self.prev);
            let b = frame(i + 1, self.prev);
            for c in 0..CHANNELS {
                self.pending.push(to_i16(a[c] + (b[c] - a[c]) * frac));
            }
            if self.pending.len() == BLOCK * CHANNELS {
                emit(&self.pending);
                self.pending.clear();
            }
            self.pos += step;
        }
        self.pos -= n as f64;
        self.prev = frame(n as isize - 1, self.prev);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn run(conv: &mut Converter, data: &[f32], ch: usize, rate: f64) -> Vec<Vec<i16>> {
        let mut out = Vec::new();
        conv.push(data, ch, rate, |b| out.push(b.to_vec()));
        out
    }

    #[test]
    fn blocos_de_10ms_a_48k() {
        let mut c = Converter::default();
        let one_sec = vec![0.25f32; 48_000 * 2];
        let blocks = run(&mut c, &one_sec, 2, 48_000.0);
        // Um segundo de entrada vira ~100 blocos (o último quadro espera o próximo pedaço).
        assert!(blocks.len() == 99 || blocks.len() == 100, "{}", blocks.len());
        assert!(blocks.iter().all(|b| b.len() == BLOCK * CHANNELS));
        assert!(blocks[0].iter().all(|&s| (s - 8191).abs() <= 1));
    }

    #[test]
    fn reamostra_44100_para_48000() {
        let mut c = Converter::default();
        let mut total = 0;
        for _ in 0..10 {
            // 10 s em pedaços de 100 ms.
            for _ in 0..10 {
                let chunk: Vec<f32> = (0..4410).flat_map(|_| [0.5f32, -0.5]).collect();
                total += run(&mut c, &chunk, 2, 44_100.0).len();
            }
        }
        assert!((999..=1000).contains(&total), "{total} blocos em 10 s");
    }

    #[test]
    fn mono_vira_estereo_e_clipa() {
        let mut c = Converter::default();
        let data = vec![2.0f32; 1000];
        let blocks = run(&mut c, &data, 1, 48_000.0);
        assert_eq!(blocks.len(), 2);
        assert!(blocks[0].iter().all(|&s| s == i16::MAX));
    }

    #[test]
    fn continuidade_entre_pedacos() {
        // Uma rampa dividida em pedaços dá o mesmo que inteira.
        let ramp: Vec<f32> = (0..9600).map(|i| (i as f32) / 9600.0).collect();
        let mut whole = Converter::default();
        let a: Vec<i16> = run(&mut whole, &ramp, 1, 32_000.0).concat();
        let mut parts = Converter::default();
        let mut b = Vec::new();
        for ch in ramp.chunks(777) {
            b.extend(run(&mut parts, ch, 1, 32_000.0).concat());
        }
        assert_eq!(a, b);
    }
}
