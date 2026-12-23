//! Studio's export off the web: a photo's bytes in, the finished file's bytes
//! out. The steps are those of the web host's export worker
//! (`host/src/studio-worker.js`), whose canvas is drawn here with tiny-skia:
//! crop, scale and turn the photo, develop it (`studio-core`), set it in its
//! frame, draw the logo and text layers, encode it with its EXIF.
//!
//! Every size in an [`Edit`] is a fraction, so one edit draws the same at any
//! size; which side it is a fraction of is said where it is used.
mod color;
mod encode;
mod frame;
mod layer;
mod photo;
mod text;

pub use color::Color;
pub use encode::Format;
pub use frame::{Background, Canvas, Edge, Pad, Scrim};
pub use layer::{Align, Fill, Font, Layer, LogoLayer, Shadow, Stroke, TextBackground, TextCase, TextLayer};
pub use text::Face;

use serde::Deserialize;

pub type Error = Box<dyn std::error::Error + Send + Sync>;
pub type Result<T> = std::result::Result<T, Error>;

/// An edit as Studio's sidecar and its export request hold it.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Edit {
    pub adjustments: Adjustments,
    /// What is kept of the photo, before it is turned: in its pixels for
    /// [`export`], in fractions of it for [`sample`].
    pub crop: Option<Rect>,
    /// Clockwise quarter turns, in degrees.
    pub rotation: i32,
    pub flip_horizontal: bool,
    pub flip_vertical: bool,
    /// The most pixels the kept photo's long edge may have; 0 for all of them.
    pub max_edge: u32,
    pub canvas: Option<Canvas>,
    pub layers: Vec<Layer>,
}

/// [`studio_core::Adjustments`] as the app names them.
#[derive(Clone, Copy, Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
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

impl From<Adjustments> for studio_core::Adjustments {
    fn from(a: Adjustments) -> Self {
        Self {
            exposure: a.exposure,
            contrast: a.contrast,
            highlights: a.highlights,
            shadows: a.shadows,
            whites: a.whites,
            blacks: a.blacks,
            temperature: a.temperature,
            tint: a.tint,
            vibrance: a.vibrance,
            saturation: a.saturation,
            clarity: a.clarity,
            sharpness: a.sharpness,
            noise_reduction: a.noise_reduction,
        }
    }
}

#[derive(Clone, Copy, Debug, Deserialize)]
pub struct Rect {
    pub x: f64,
    pub y: f64,
    pub width: f64,
    pub height: f64,
}

/// A brand mark the logo layers name by `key`.
#[derive(Clone, Debug, Deserialize)]
pub struct Logo {
    pub key: String,
    pub svg: String,
    /// Width over height.
    pub aspect: f32,
    /// The one colour the mark is drawn in; its own colours without.
    pub color: Option<Color>,
}

/// Develops and composes the photo in `source` (a JPEG, PNG, WebP,
/// GIF or BMP file) and encodes it. `quality` is 0 to 1; PNG has none.
pub fn export(source: &[u8], edit: &Edit, faces: &[Face], logos: &[Logo], format: Format, quality: f32) -> Result<Vec<u8>> {
    let photo = photo::decode(source)?;
    let developed = photo::develop(photo.pixels, edit, edit.crop)?;
    let mut out = frame::compose(developed, edit.canvas.as_ref())?;
    for layer in &edit.layers {
        layer::draw(&mut out, layer, faces, logos)?;
    }
    encode::encode(out, format, quality, photo.exif)
}

/// How bright the developed, framed photo is under each region (0 to 1), for
/// a frame's ink to stand out from it. Regions are fractions of the output.
pub fn sample(source: &[u8], edit: &Edit, regions: &[Rect]) -> Result<Vec<f64>> {
    let photo = photo::decode(source)?.pixels;
    let (width, height) = (f64::from(photo.width()), f64::from(photo.height()));
    let crop = edit.crop.map(|c| Rect { x: c.x * width, y: c.y * height, width: c.width * width, height: c.height * height });
    let out = frame::compose(photo::develop(photo, edit, crop)?, edit.canvas.as_ref())?;
    Ok(regions.iter().map(|region| luminance(&out, region)).collect())
}

/// The mean luma of every fourth pixel in a region; the ink templates choose
/// for a region that is empty reads as on a dark photo.
fn luminance(image: &resvg::tiny_skia::Pixmap, region: &Rect) -> f64 {
    let (w, h) = (image.width() as usize, image.height() as usize);
    let edge = |at: f64, size: usize| (at * size as f64).round().clamp(0.0, size as f64) as usize;
    let (left, right) = (edge(region.x, w), edge(region.x + region.width, w));
    let (top, bottom) = (edge(region.y, h), edge(region.y + region.height, h));
    if right <= left || bottom <= top {
        return 0.3;
    }
    let pixels = (top..bottom).flat_map(|y| &image.pixels()[y * w + left..y * w + right]).step_by(4);
    let (sum, count) = pixels.fold((0.0, 0u32), |(sum, count), pixel| {
        let c = pixel.demultiply();
        (sum + 0.299 * f64::from(c.red()) + 0.587 * f64::from(c.green()) + 0.114 * f64::from(c.blue()), count + 1)
    });
    sum / f64::from(count) / 255.0
}
