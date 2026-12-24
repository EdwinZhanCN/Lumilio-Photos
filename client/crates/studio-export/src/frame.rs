//! The frame: room around the photo and what fills it, the photo's corners,
//! the scrim over it, the vignette and the output's corners.
use crate::{Color, Result};
use image::{Rgb, RgbImage, RgbaImage, buffer::ConvertBuffer, imageops};
use resvg::tiny_skia::{
    BlendMode, Color as Paint8, FillRule, FilterQuality, GradientStop, LinearGradient, Mask, Paint, Path, PathBuilder, Pattern, Pixmap, PixmapPaint, Point, RadialGradient, Rect, Shader, SpreadMode,
    Transform,
};
use serde::Deserialize;

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Canvas {
    pub pad: Pad,
    pub background: Background,
    /// The output's corner radius, of its short edge.
    pub outer_radius: f32,
    /// The photo's corner radius, of its short edge.
    pub inner_radius: f32,
    pub scrim: Option<Scrim>,
    /// How much the corners darken, 0 to 1.
    pub vignette: f32,
}

/// Room around the photo, each side of the photo's short edge.
#[derive(Clone, Copy, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Pad {
    pub top: f32,
    pub right: f32,
    pub bottom: f32,
    pub left: f32,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum Background {
    Solid {
        color: Color,
    },
    /// `angle` in degrees: 0 runs left to right, 90 top to bottom.
    Gradient {
        from: Color,
        to: Color,
        angle: f32,
    },
    /// The photo covering the output `overscan` times over, blurred by `blur`
    /// of the output's short edge, and darkened (below 0) or lightened.
    Frosted {
        blur: f32,
        brightness: f32,
        overscan: f32,
    },
}

impl Default for Background {
    fn default() -> Self {
        Self::Solid { color: Color::WHITE }
    }
}

/// A wash over one edge of the photo, for text on it to stay readable.
#[derive(Clone, Copy, Debug, Deserialize)]
pub struct Scrim {
    pub edge: Edge,
    /// Its colour inside the photo.
    pub from: Color,
    /// Its colour at the edge.
    pub to: Color,
    /// Of the photo's height.
    pub height: f32,
}

#[derive(Clone, Copy, Debug, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Edge {
    Top,
    Bottom,
}

/// Sets the photo in its frame, drawn in this order: background, photo,
/// scrim, vignette, corners.
pub fn compose(photo: RgbaImage, canvas: Option<&Canvas>) -> Result<Pixmap> {
    let Some(canvas) = canvas else { return pixmap_of(photo) };
    let (photo_width, photo_height) = (photo.width() as f32, photo.height() as f32);
    let short = photo_width.min(photo_height);
    let side = |pad: f32| (pad * short).round().max(0.0);
    let (left, top) = (side(canvas.pad.left), side(canvas.pad.top));
    let (width, height) = (photo_width + left + side(canvas.pad.right), photo_height + top + side(canvas.pad.bottom));
    let mut out = Pixmap::new(width as u32, height as u32).ok_or("the framed photo is too large")?;
    let whole = Rect::from_xywh(0.0, 0.0, width, height).ok_or("the framed photo is empty")?;

    match canvas.background {
        Background::Solid { color } => out.fill(color.into()),
        Background::Gradient { from, to, angle } => {
            let (sin, cos) = angle.to_radians().sin_cos();
            let reach = width.hypot(height) / 2.0;
            let end = |side: f32| Point::from_xy(width / 2.0 + side * cos * reach, height / 2.0 + side * sin * reach);
            let shader = linear_gradient(end(-1.0), end(1.0), from.into(), to.into());
            out.fill_rect(whole, &paint(shader, BlendMode::SourceOver), Transform::identity(), None);
        }
        Background::Frosted { blur, brightness, overscan } => {
            frost(&mut out, &photo, blur * width.min(height), overscan);
            let brightness = brightness.clamp(-1.0, 1.0);
            let (level, blend) = if brightness > 0.0 { (brightness, BlendMode::Plus) } else { (1.0 + brightness, BlendMode::Multiply) };
            let shader = Shader::SolidColor(grey(level));
            out.fill_rect(whole, &paint(shader, blend), Transform::identity(), None);
        }
    }

    let photo = pixmap_of(photo)?;
    let place = Rect::from_xywh(left, top, photo_width, photo_height).ok_or("the photo is empty")?;
    let rounded = (canvas.inner_radius > 0.0).then(|| rounded_rect(place, canvas.inner_radius * short)).flatten();
    let clip = rounded.as_ref().map(|path| {
        let mut mask = Mask::new(out.width(), out.height()).expect("the output's own size");
        mask.fill_path(path, FillRule::Winding, true, Transform::identity());
        mask
    });
    let shader = Pattern::new(photo.as_ref(), SpreadMode::Pad, FilterQuality::Nearest, 1.0, Transform::from_translate(left, top));
    out.fill_rect(place, &paint(shader, BlendMode::SourceOver), Transform::identity(), clip.as_ref());
    if let Some(scrim) = canvas.scrim {
        let band = scrim.height.clamp(0.0, 1.0) * photo_height;
        let (y, inside, edge) = match scrim.edge {
            Edge::Top => (top, top + band, top),
            Edge::Bottom => (top + photo_height - band, top + photo_height - band, top + photo_height),
        };
        if let Some(rect) = Rect::from_xywh(left, y, photo_width, band) {
            let shader = linear_gradient(Point::from_xy(0.0, inside), Point::from_xy(0.0, edge), scrim.from.into(), scrim.to.into());
            out.fill_rect(rect, &paint(shader, BlendMode::SourceOver), Transform::identity(), clip.as_ref());
        }
    }

    let vignette = canvas.vignette.clamp(0.0, 1.0);
    if vignette > 0.0 {
        let stops = (0..=16).map(|i| {
            let t = i as f32 / 16.0;
            GradientStop::new(t, grey(1.0 - t * t * vignette))
        });
        let centre = Point::from_xy(width / 2.0, height / 2.0);
        let shader = RadialGradient::new(centre, 0.0, centre, width.hypot(height) / 2.0, stops.collect(), SpreadMode::Pad, Transform::identity()).ok_or("the framed photo is too small")?;
        out.fill_rect(whole, &paint(shader, BlendMode::Multiply), Transform::identity(), None);
    }

    if canvas.outer_radius > 0.0
        && let Some(path) = rounded_rect(whole, canvas.outer_radius * width.min(height))
    {
        let mut mask = Mask::new(out.width(), out.height()).expect("the output's own size");
        mask.fill_path(&path, FillRule::Winding, true, Transform::identity());
        out.apply_mask(&mask);
    }
    Ok(out)
}

/// Fills `out` with the blurred photo. A wide blur keeps no detail, so it is
/// made on a small copy and scaled up.
fn frost(out: &mut Pixmap, photo: &RgbaImage, sigma: f32, overscan: f32) {
    let (width, height) = (out.width() as f32, out.height() as f32);
    let shrink = (sigma / 4.0).max(1.0);
    let cover = (width / photo.width() as f32).max(height / photo.height() as f32) * overscan.max(1.0);
    let edge = |edge: u32| ((edge as f32 * cover / shrink).round() as u32).max(1);
    let rgb: RgbImage = photo.convert();
    let mut small = if cover / shrink < 1.0 {
        imageops::thumbnail(&rgb, edge(rgb.width()), edge(rgb.height()))
    } else {
        imageops::resize(&rgb, edge(rgb.width()), edge(rgb.height()), imageops::FilterType::Triangle)
    };
    if sigma > 0.5 {
        small = imageops::fast_blur(&small, sigma / shrink);
    }
    let opaque: Vec<u8> = small.pixels().flat_map(|Rgb([r, g, b])| [*r, *g, *b, 255]).collect();
    let small = RgbaImage::from_raw(small.width(), small.height(), opaque).expect("four bytes a pixel");
    let scale = (small.width() as f32, small.height() as f32);
    let Ok(small) = pixmap_of(small) else { return };
    let place = Transform::from_scale(shrink, shrink).post_translate((width - scale.0 * shrink) / 2.0, (height - scale.1 * shrink) / 2.0);
    out.draw_pixmap(0, 0, small.as_ref(), &PixmapPaint { quality: FilterQuality::Bilinear, ..Default::default() }, place, None);
}

/// Straight-alpha pixels as a canvas holds them.
pub fn pixmap_of(image: RgbaImage) -> Result<Pixmap> {
    let mut pixmap = Pixmap::new(image.width(), image.height()).ok_or("the photo is empty or too large")?;
    for (to, from) in pixmap.pixels_mut().iter_mut().zip(image.pixels()) {
        let [r, g, b, a] = from.0;
        *to = resvg::tiny_skia::ColorU8::from_rgba(r, g, b, a).premultiply();
    }
    Ok(pixmap)
}

pub fn paint(shader: Shader<'_>, blend_mode: BlendMode) -> Paint<'_> {
    Paint { shader, blend_mode, ..Default::default() }
}

fn grey(level: f32) -> Paint8 {
    let level = (level.clamp(0.0, 1.0) * 255.0).round() as u8;
    Paint8::from_rgba8(level, level, level, 255)
}

fn linear_gradient(from: Point, to: Point, first: Paint8, last: Paint8) -> Shader<'static> {
    let stops = vec![GradientStop::new(0.0, first), GradientStop::new(1.0, last)];
    LinearGradient::new(from, to, stops, SpreadMode::Pad, Transform::identity()).unwrap_or(Shader::SolidColor(last))
}

fn rounded_rect(rect: Rect, radius: f32) -> Option<Path> {
    /// How far a cubic's handles reach to follow a quarter circle.
    const ARC: f32 = 0.552_284_8;
    let r = radius.min(rect.width() / 2.0).min(rect.height() / 2.0);
    let k = r * (1.0 - ARC);
    let (l, t, right, b) = (rect.left(), rect.top(), rect.right(), rect.bottom());
    let mut path = PathBuilder::new();
    path.move_to(l + r, t);
    path.line_to(right - r, t);
    path.cubic_to(right - k, t, right, t + k, right, t + r);
    path.line_to(right, b - r);
    path.cubic_to(right, b - k, right - k, b, right - r, b);
    path.line_to(l + r, b);
    path.cubic_to(l + k, b, l, b - k, l, b - r);
    path.line_to(l, t + r);
    path.cubic_to(l, t + k, l + k, t, l + r, t);
    path.close();
    path.finish()
}
