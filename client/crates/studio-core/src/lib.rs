//! Studio's develop on the CPU: the same maths as the preview's shader
//! (`src/features/studio/develop.wgsl`; `tests/shader.rs` holds the two
//! together). The web host's export worker (`host/crates/studio-wasm`) and the
//! native export (`crates/studio-export`) run it at full size.

const LUMA_R: f32 = 0.2126;
const LUMA_G: f32 = 0.7152;
const LUMA_B: f32 = 0.0722;

/// The develop sliders in the app's units: exposure in stops, the others
/// -100..100 (sharpness and noise reduction 0..100). 0 changes nothing.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Adjustments {
    pub exposure: f32,
    pub contrast: f32,
    pub highlights: f32,
    pub shadows: f32,
    pub whites: f32,
    pub blacks: f32,
    pub temperature: f32,
    pub tint: f32,
    pub vibrance: f32,
    pub saturation: f32,
    pub clarity: f32,
    pub sharpness: f32,
    pub noise_reduction: f32,
}

impl Adjustments {
    /// Whether the pixels around one change it.
    fn reads_neighbours(&self) -> bool {
        self.shadows != 0.0 || self.blacks != 0.0 || self.sharpness != 0.0 || self.noise_reduction != 0.0
    }
}

/// Develops `width` pixels a row of 8-bit sRGB RGBA; alpha is kept.
///
/// # Panics
/// When `rgba` is not whole rows of `width` pixels.
pub fn develop(rgba: &[u8], width: usize, adjustments: &Adjustments) -> Vec<u8> {
    let mut out = rgba.to_vec();
    if *adjustments == Adjustments::default() || rgba.is_empty() {
        return out;
    }
    let row = width * 4;
    assert!(row > 0 && rgba.len().is_multiple_of(row), "{} bytes are not rows of {width} pixels", rgba.len());
    let source = Source { rgba, width, height: rgba.len() / row, linear: std::array::from_fn(|v| srgb_to_linear(v as f32 / 255.0)) };
    // Every row stands alone, so threads share them out. wasm has one thread.
    let threads = if cfg!(target_family = "wasm") { 1 } else { std::thread::available_parallelism().map_or(1, usize::from) };
    let rows = source.height.div_ceil(threads);
    if threads == 1 {
        develop_rows(&source, 0, &mut out, adjustments);
    } else {
        std::thread::scope(|scope| {
            for (i, band) in out.chunks_mut(rows * row).enumerate() {
                let source = &source;
                scope.spawn(move || develop_rows(source, i * rows, band, adjustments));
            }
        });
    }
    out
}

struct Source<'a> {
    rgba: &'a [u8],
    width: usize,
    height: usize,
    /// Each 8-bit sRGB level in linear light.
    linear: [f32; 256],
}

impl Source<'_> {
    fn pixel(&self, x: usize, y: usize) -> [f32; 3] {
        let at = (y * self.width + x) * 4;
        [0, 1, 2].map(|c| self.linear[self.rgba[at + c] as usize])
    }

    /// The mean of the 3 by 3 pixels around one, the edge's repeated past it.
    fn blurred(&self, x: usize, y: usize) -> [f32; 3] {
        let mut sum = [0.0; 3];
        for yy in [y.saturating_sub(1), y, (y + 1).min(self.height - 1)] {
            for xx in [x.saturating_sub(1), x, (x + 1).min(self.width - 1)] {
                let color = self.pixel(xx, yy);
                for c in 0..3 {
                    sum[c] += color[c];
                }
            }
        }
        sum.map(|v| v / 9.0)
    }
}

fn develop_rows(source: &Source, first: usize, out: &mut [u8], a: &Adjustments) {
    let neighbours = a.reads_neighbours();
    for (i, pixel) in out.as_chunks_mut::<4>().0.iter_mut().enumerate() {
        let (x, y) = (i % source.width, first + i / source.width);
        let mut color = source.pixel(x, y);
        let blurred = if neighbours { source.blurred(x, y) } else { color };
        color = apply_noise_reduction(color, blurred, a.noise_reduction / 100.0);
        color = apply_sharpness(color, blurred, a.sharpness / 100.0);
        color = apply_exposure(color, a.exposure);
        color = apply_highlights_adjustment(color, a.highlights / 100.0);
        color = apply_tonal_adjustments(color, blurred, a.contrast / 100.0, a.shadows / 100.0, a.whites / 100.0, a.blacks / 100.0);
        color = apply_white_balance(color, a.temperature / 100.0, a.tint / 100.0);
        color = apply_creative_color(color, a.saturation / 100.0, a.vibrance / 100.0);
        color = apply_clarity(color, a.clarity / 100.0);
        for c in 0..3 {
            pixel[c] = (linear_to_srgb(color[c]) * 255.0).round() as u8;
        }
    }
}

fn luma(c: [f32; 3]) -> f32 {
    c[0] * LUMA_R + c[1] * LUMA_G + c[2] * LUMA_B
}

fn srgb_to_linear(c: f32) -> f32 {
    if c <= 0.04045 {
        c / 12.92
    } else {
        ((c + 0.055) / 1.055).powf(2.4)
    }
}

fn linear_to_srgb(c: f32) -> f32 {
    let c = c.clamp(0.0, 1.0);
    if c <= 0.0031308 {
        c * 12.92
    } else {
        1.055 * c.powf(1.0 / 2.4) - 0.055
    }
}

fn mix(a: f32, b: f32, t: f32) -> f32 {
    a * (1.0 - t) + b * t
}

fn mix3(a: [f32; 3], b: [f32; 3], t: f32) -> [f32; 3] {
    [mix(a[0], b[0], t), mix(a[1], b[1], t), mix(a[2], b[2], t)]
}

fn smoothstep(edge0: f32, edge1: f32, x: f32) -> f32 {
    let t = ((x - edge0) / (edge1 - edge0)).clamp(0.0, 1.0);
    t * t * (3.0 - 2.0 * t)
}

fn apply_exposure(color: [f32; 3], exposure_adj: f32) -> [f32; 3] {
    if exposure_adj == 0.0 {
        return color;
    }
    let factor = 2.0_f32.powf(exposure_adj);
    [color[0] * factor, color[1] * factor, color[2] * factor]
}

fn shadow_mult(lum: f32, shadows: f32, blacks: f32) -> f32 {
    let safe_luma = lum.max(0.0001);
    let mut mult = 1.0;
    if blacks != 0.0 {
        let limit = 0.05;
        if safe_luma < limit {
            let x = safe_luma / limit;
            let mask = (1.0 - x) * (1.0 - x);
            let factor = 2.0_f32.powf(blacks * 0.75).min(3.9);
            mult *= mix(1.0, factor, mask);
        }
    }
    if shadows != 0.0 {
        let limit = 0.1;
        if safe_luma < limit {
            let x = safe_luma / limit;
            let mask = (1.0 - x) * (1.0 - x);
            let factor = 2.0_f32.powf(shadows * 1.5).min(3.9);
            mult *= mix(1.0, factor, mask);
        }
    }
    mult
}

fn apply_tonal_adjustments(
    mut color: [f32; 3],
    blurred: [f32; 3],
    contrast: f32,
    shadows: f32,
    whites: f32,
    blacks: f32,
) -> [f32; 3] {
    let mut blurred_linear = blurred;
    if whites != 0.0 {
        let white_level = 1.0 - whites * 0.25;
        let w_mult = 1.0 / white_level.max(0.01);
        for c in &mut color {
            *c *= w_mult;
        }
        for c in &mut blurred_linear {
            *c *= w_mult;
        }
    }

    let pixel_luma = luma(color.map(|v| v.max(0.0)));
    let blurred_luma = luma(blurred_linear.map(|v| v.max(0.0)));
    let edge_diff = pixel_luma.max(0.0001).sqrt() - blurred_luma.max(0.0001).sqrt();
    let halo_protection = smoothstep(0.05, 0.25, edge_diff.abs());

    if shadows != 0.0 || blacks != 0.0 {
        let spatial_mult = shadow_mult(blurred_luma, shadows, blacks);
        let pixel_mult = shadow_mult(pixel_luma, shadows, blacks);
        let final_mult = mix(spatial_mult, pixel_mult, halo_protection);
        for c in &mut color {
            *c *= final_mult;
        }
    }

    if contrast != 0.0 {
        let strength = 2.0_f32.powf(contrast * 1.25);
        let gamma = 2.2;
        for c in &mut color {
            let safe = c.max(0.0);
            let perceptual = safe.powf(1.0 / gamma).clamp(0.0, 1.0);
            let curved = if perceptual < 0.5 {
                0.5 * (2.0 * perceptual).powf(strength)
            } else {
                1.0 - 0.5 * (2.0 * (1.0 - perceptual)).powf(strength)
            };
            let adjusted = curved.powf(gamma);
            let t = smoothstep(1.0, 1.01, safe);
            *c = mix(adjusted, *c, t);
        }
    }

    color
}

fn apply_highlights_adjustment(color: [f32; 3], highlights: f32) -> [f32; 3] {
    if highlights == 0.0 {
        return color;
    }
    let pixel_luma = luma(color.map(|v| v.max(0.0)));
    let highlight_mask = smoothstep(0.3, 0.95, (pixel_luma.max(0.0001) * 1.5).tanh());
    if highlight_mask < 0.001 {
        return color;
    }

    let new_color = if highlights < 0.0 {
        let new_luma = if pixel_luma <= 1.0 {
            pixel_luma.powf(1.0 - highlights * 1.75)
        } else {
            let excess = pixel_luma - 1.0;
            1.0 + excess / (1.0 + excess * -highlights * 6.0)
        };
        let scaled = color.map(|v| v * (new_luma / pixel_luma.max(0.0001)));
        let desat = smoothstep(1.0, 10.0, pixel_luma);
        mix3(scaled, [new_luma; 3], desat)
    } else {
        let factor = 2.0_f32.powf(highlights * 1.75);
        [color[0] * factor, color[1] * factor, color[2] * factor]
    };

    mix3(color, new_color, highlight_mask)
}

fn apply_white_balance(color: [f32; 3], temperature: f32, tint: f32) -> [f32; 3] {
    [
        color[0] * (1.0 + temperature * 0.2) * (1.0 + tint * 0.25),
        color[1] * (1.0 + temperature * 0.05) * (1.0 - tint * 0.25),
        color[2] * (1.0 - temperature * 0.2) * (1.0 + tint * 0.25),
    ]
}

fn apply_creative_color(color: [f32; 3], saturation: f32, vibrance: f32) -> [f32; 3] {
    let mut processed = color;
    let lum = luma(processed);

    if saturation != 0.0 {
        processed = [
            mix(lum, processed[0], 1.0 + saturation),
            mix(lum, processed[1], 1.0 + saturation),
            mix(lum, processed[2], 1.0 + saturation),
        ];
    }
    if vibrance == 0.0 {
        return processed;
    }

    let c_max = processed[0].max(processed[1]).max(processed[2]);
    let c_min = processed[0].min(processed[1]).min(processed[2]);
    let delta = c_max - c_min;
    if delta < 0.02 {
        return processed;
    }

    let current_sat = delta / c_max.max(0.001);
    let amount = if vibrance > 0.0 {
        let sat_mask = 1.0 - smoothstep(0.4, 0.9, current_sat);
        vibrance * sat_mask * 3.0
    } else {
        let desat_mask = 1.0 - smoothstep(0.2, 0.8, current_sat);
        vibrance * desat_mask
    };

    [
        mix(lum, processed[0], 1.0 + amount),
        mix(lum, processed[1], 1.0 + amount),
        mix(lum, processed[2], 1.0 + amount),
    ]
}

fn apply_clarity(color: [f32; 3], clarity: f32) -> [f32; 3] {
    if clarity == 0.0 {
        return color;
    }
    let lum = luma(color);
    let factor = 1.0 + clarity * 0.18;
    [
        lum + (color[0] - lum) * factor,
        lum + (color[1] - lum) * factor,
        lum + (color[2] - lum) * factor,
    ]
}

fn apply_sharpness(color: [f32; 3], blurred: [f32; 3], sharpness: f32) -> [f32; 3] {
    if sharpness <= 0.0 {
        return color;
    }
    let amount = sharpness * 0.65;
    [
        (color[0] + (color[0] - blurred[0]) * amount).max(0.0),
        (color[1] + (color[1] - blurred[1]) * amount).max(0.0),
        (color[2] + (color[2] - blurred[2]) * amount).max(0.0),
    ]
}

fn apply_noise_reduction(color: [f32; 3], blurred: [f32; 3], amount: f32) -> [f32; 3] {
    let amount = amount.clamp(0.0, 1.0);
    if amount <= 0.0 {
        return color;
    }
    mix3(color, blurred, amount * 0.75)
}
