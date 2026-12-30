//! Prévia da transmissão: quadro reduzido (média por blocos) e JPEG em data URL.
//!
//! A captura guarda o quadro reduzido mais recente num slot compartilhado: a
//! cada quadro enquanto a janela do app mostra a prévia (tempo real, pelo canal
//! binário `LiveSink`), senão um por segundo. A sala recebe uma foto de 320 px
//! a cada 60 s.
use std::sync::Mutex;

use base64::Engine;
use tauri::ipc::{Channel, InvokeResponseBody};

/// Largura da prévia mostrada no próprio app.
pub const LOCAL_W: usize = 640;
/// Qualidade do JPEG da prévia local.
const LOCAL_QUALITY: u8 = 70;

/// Canal para a janela do app receber a prévia ao vivo (JPEG cru por quadro).
/// None: ninguém olhando (janela escondida ou fora da tela ao vivo).
pub type LiveSink = Mutex<Option<Channel<InvokeResponseBody>>>;
/// Largura da foto enviada à sala.
pub const ROOM_W: usize = 320;
/// Limite do servidor para a foto da sala (a data URL inteira).
pub const ROOM_MAX_BYTES: usize = 48 * 1024;
pub const PREFIX: &str = "data:image/jpeg;base64,";

/// Quadro RGB (3 bytes por pixel, sem preenchimento entre linhas).
#[derive(Debug, Clone, PartialEq)]
pub struct PreviewFrame {
    pub width: usize,
    pub height: usize,
    pub rgb: Vec<u8>,
}

/// Altura proporcional a `tw` (mínimo 1).
fn scaled_height(w: usize, h: usize, tw: usize) -> usize {
    ((h * tw + w / 2) / w).max(1)
}

/// Reduz uma imagem `w`×`h` para `tw` de largura (sem ampliar), tirando a média
/// de cada bloco de pixels (no máximo 4×4 amostras por bloco, para uma tela 4K
/// custar o mesmo que uma 1080p). `px(x, y)` devolve o RGB do pixel de origem.
pub fn downscale(w: usize, h: usize, tw: usize, px: impl Fn(usize, usize) -> [u8; 3]) -> PreviewFrame {
    if w == 0 || h == 0 {
        return PreviewFrame { width: 0, height: 0, rgb: Vec::new() };
    }
    let tw = tw.clamp(1, w);
    let th = scaled_height(w, h, tw);
    let mut rgb = Vec::with_capacity(tw * th * 3);
    for oy in 0..th {
        let y0 = oy * h / th;
        let y1 = ((oy + 1) * h / th).max(y0 + 1);
        let sy = ((y1 - y0) / 4).max(1);
        for ox in 0..tw {
            let x0 = ox * w / tw;
            let x1 = ((ox + 1) * w / tw).max(x0 + 1);
            let sx = ((x1 - x0) / 4).max(1);
            let mut sum = [0u32; 3];
            let mut n = 0u32;
            for y in (y0..y1).step_by(sy) {
                for x in (x0..x1).step_by(sx) {
                    let p = px(x, y);
                    sum[0] += p[0] as u32;
                    sum[1] += p[1] as u32;
                    sum[2] += p[2] as u32;
                    n += 1;
                }
            }
            rgb.extend(sum.map(|s| ((s + n / 2) / n) as u8));
        }
    }
    PreviewFrame { width: tw, height: th, rgb }
}

/// Reduz um quadro BGRA (o "ARGB" do libyuv/DesktopFrame, com `stride` bytes por linha).
#[cfg(test)]
pub fn downscale_bgra(data: &[u8], stride: usize, w: usize, h: usize, tw: usize) -> PreviewFrame {
    if data.len() < stride * h.saturating_sub(1) + w * 4 {
        return PreviewFrame { width: 0, height: 0, rgb: Vec::new() };
    }
    downscale(w, h, tw, |x, y| {
        let i = y * stride + x * 4;
        [data[i + 2], data[i + 1], data[i]]
    })
}

/// Reduz um quadro I420 (planos Y, U e V com seus strides), convertendo para RGB (BT.601).
#[cfg(test)]
#[allow(clippy::too_many_arguments)]
pub fn downscale_i420(y: &[u8], sy: usize, u: &[u8], su: usize, v: &[u8], sv: usize, w: usize, h: usize, tw: usize) -> PreviewFrame {
    downscale(w, h, tw, |x, row| {
        let yy = y[row * sy + x] as f32 - 16.0;
        let uu = u[(row / 2) * su + x / 2] as f32 - 128.0;
        let vv = v[(row / 2) * sv + x / 2] as f32 - 128.0;
        let c = |f: f32| f.round().clamp(0.0, 255.0) as u8;
        [c(1.164 * yy + 1.596 * vv), c(1.164 * yy - 0.392 * uu - 0.813 * vv), c(1.164 * yy + 2.017 * uu)]
    })
}

/// Reduz um quadro já em RGB.
pub fn downscale_rgb(f: &PreviewFrame, tw: usize) -> PreviewFrame {
    downscale(f.width, f.height, tw, |x, y| {
        let i = (y * f.width + x) * 3;
        [f.rgb[i], f.rgb[i + 1], f.rgb[i + 2]]
    })
}

/// JPEG do quadro na qualidade pedida (1–100).
pub fn encode_jpeg(f: &PreviewFrame, quality: u8) -> Option<Vec<u8>> {
    if f.width == 0 || f.height == 0 || f.width > u16::MAX as usize || f.height > u16::MAX as usize {
        return None;
    }
    let mut out = Vec::new();
    jpeg_encoder::Encoder::new(&mut out, quality)
        .encode(&f.rgb, f.width as u16, f.height as u16, jpeg_encoder::ColorType::Rgb)
        .ok()?;
    Some(out)
}

pub fn data_url(jpeg: &[u8]) -> String {
    format!("{PREFIX}{}", base64::engine::general_purpose::STANDARD.encode(jpeg))
}

/// Prévia nítida para a janela do app (~640 px), em JPEG cru.
pub fn local_jpeg(f: &PreviewFrame) -> Option<Vec<u8>> {
    if f.width > LOCAL_W {
        encode_jpeg(&downscale_rgb(f, LOCAL_W), LOCAL_QUALITY)
    } else {
        encode_jpeg(f, LOCAL_QUALITY)
    }
}

/// Foto para a sala: 320 px, qualidade ~60, baixando até caber em 48 KB
/// (None se nem assim couber).
pub fn room_preview(f: &PreviewFrame) -> Option<String> {
    let small = if f.width > ROOM_W { downscale_rgb(f, ROOM_W) } else { f.clone() };
    for q in [60, 45, 30, 20] {
        let url = data_url(&encode_jpeg(&small, q)?);
        if url.len() <= ROOM_MAX_BYTES {
            return Some(url);
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn media_por_blocos() {
        // 4×2 BGRA: metade esquerda vermelha, direita azul → 2×1.
        let mut data = Vec::new();
        for _ in 0..2 {
            for x in 0..4 {
                data.extend(if x < 2 { [0, 0, 255, 255] } else { [255, 0, 0, 255] });
            }
        }
        let f = downscale_bgra(&data, 16, 4, 2, 2);
        assert_eq!((f.width, f.height), (2, 1));
        assert_eq!(f.rgb, vec![255, 0, 0, 0, 0, 255]);

        // Média de cinzas 0 e 100 num bloco 2×1.
        let f = downscale(2, 1, 1, |x, _| if x == 0 { [0; 3] } else { [100; 3] });
        assert_eq!(f.rgb, vec![50, 50, 50]);

        // Blocos grandes (4K → 480, 8×8) usam amostras espaçadas dentro do próprio bloco.
        let f = downscale(3840, 2160, 480, |x, y| [(x / 8) as u8, (y / 8) as u8, 7]);
        assert_eq!((f.width, f.height), (480, 270));
        assert_eq!(&f.rgb[..6], &[0, 0, 7, 1, 0, 7]);
        let last = (269 * 480 + 479) * 3;
        assert_eq!(&f.rgb[last..last + 3], &[(479 % 256) as u8, (269 % 256) as u8, 7]);
    }

    #[test]
    fn mantem_proporcao_e_nao_amplia() {
        let f = downscale(1920, 1080, 480, |_, _| [1, 2, 3]);
        assert_eq!((f.width, f.height), (480, 270));
        assert_eq!(f.rgb.len(), 480 * 270 * 3);
        assert!(f.rgb.chunks(3).all(|p| p == [1, 2, 3]));
        let f = downscale(300, 200, 480, |_, _| [0; 3]);
        assert_eq!((f.width, f.height), (300, 200));
        let f = downscale(3440, 1440, 320, |_, _| [0; 3]);
        assert_eq!((f.width, f.height), (320, 134));
        assert_eq!(downscale(0, 10, 320, |_, _| [0; 3]).width, 0);
    }

    #[test]
    fn stride_maior_que_a_linha() {
        // 2×2 com 4 bytes de preenchimento por linha.
        let data = [10, 20, 30, 0, 10, 20, 30, 0, 9, 9, 9, 9, 10, 20, 30, 0, 10, 20, 30, 0, 9, 9, 9, 9];
        let f = downscale_bgra(&data, 12, 2, 2, 1);
        assert_eq!(f.rgb, vec![30, 20, 10]);
        // Buffer curto não explode.
        assert_eq!(downscale_bgra(&data[..10], 12, 2, 2, 1).width, 0);
    }

    #[test]
    fn i420_cinza() {
        let (w, h) = (4, 4);
        let y = vec![126u8; w * h];
        let u = vec![128u8; 4];
        let v = vec![128u8; 4];
        let f = downscale_i420(&y, w, &u, 2, &v, 2, w, h, 2);
        assert_eq!((f.width, f.height), (2, 2));
        assert!(f.rgb.iter().all(|&c| (127..=129).contains(&c)), "{:?}", f.rgb);
    }

    fn padrao(w: usize, h: usize) -> PreviewFrame {
        let mut rgb = Vec::with_capacity(w * h * 3);
        for y in 0..h {
            for x in 0..w {
                rgb.extend([(x * 255 / w) as u8, (y * 255 / h) as u8, ((x ^ y) & 0xff) as u8]);
            }
        }
        PreviewFrame { width: w, height: h, rgb }
    }

    #[test]
    fn jpeg_valido_em_data_url() {
        let f = padrao(480, 270);
        let jpeg = encode_jpeg(&f, 75).unwrap();
        assert_eq!(&jpeg[..2], &[0xFF, 0xD8]);
        assert_eq!(&jpeg[jpeg.len() - 2..], &[0xFF, 0xD9]);
        let local = local_jpeg(&f).unwrap();
        assert_eq!(&local[..2], &[0xFF, 0xD8]);
        let url = room_preview(&f).unwrap();
        assert!(url.starts_with(PREFIX));
        let back = base64::engine::general_purpose::STANDARD.decode(&url[PREFIX.len()..]).unwrap();
        assert_eq!(&back[..2], &[0xFF, 0xD8]);
        assert!(encode_jpeg(&PreviewFrame { width: 0, height: 0, rgb: vec![] }, 60).is_none());
    }

    #[test]
    fn foto_da_sala_cabe_no_limite() {
        let url = room_preview(&padrao(480, 270)).unwrap();
        assert!(url.starts_with(PREFIX));
        assert!(url.len() <= ROOM_MAX_BYTES, "{}", url.len());

        // Ruído puro não comprime: baixa a qualidade e, se nem assim couber, desiste.
        let mut seed: u32 = 1;
        let mut ruido = PreviewFrame { width: 320, height: 320, rgb: Vec::new() };
        for _ in 0..320 * 320 * 3 {
            seed = seed.wrapping_mul(1_103_515_245).wrapping_add(12_345);
            ruido.rgb.push((seed >> 16) as u8);
        }
        if let Some(u) = room_preview(&ruido) {
            assert!(u.len() <= ROOM_MAX_BYTES);
        }
    }
}
