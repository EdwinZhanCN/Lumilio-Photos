//! The layers over the framed photo: brand marks and text. Positions are
//! fractions of the output, sizes of its width.
use crate::{Color, Face, Logo, Result, frame::paint, text};
use resvg::{
    tiny_skia::{BlendMode, FillRule, FilterQuality, IntRect, LineJoin, Path, Pixmap, PixmapPaint, PremultipliedColorU8, Rect, Shader, Stroke as Outline, Transform},
    usvg,
};
use serde::Deserialize;

#[derive(Clone, Debug, Deserialize)]
#[serde(tag = "type", rename_all = "camelCase")]
pub enum Layer {
    Text(TextLayer),
    Logo(LogoLayer),
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TextLayer {
    /// The block's centre.
    pub x: f32,
    pub y: f32,
    /// Clockwise degrees.
    #[serde(default)]
    pub rotation: f32,
    #[serde(default = "one")]
    pub opacity: f32,
    pub shadow: Option<Shadow>,
    pub text: String,
    pub font: Font,
    #[serde(default)]
    pub text_case: TextCase,
    #[serde(default)]
    pub align: Align,
    pub fill: Fill,
    pub stroke: Option<Stroke>,
    pub background: Option<TextBackground>,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct LogoLayer {
    pub x: f32,
    pub y: f32,
    #[serde(default)]
    pub rotation: f32,
    #[serde(default = "one")]
    pub opacity: f32,
    pub shadow: Option<Shadow>,
    pub brand: String,
    pub variant: String,
    pub color: Option<String>,
    /// The mark's width.
    pub size: f32,
}

#[derive(Clone, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Font {
    pub family: String,
    pub weight: u16,
    #[serde(default)]
    pub italic: bool,
    /// The font size.
    pub size: f32,
    /// Letter spacing, of the font size.
    #[serde(default)]
    pub tracking: f32,
    /// The line box, of the font size.
    pub line_height: f32,
}

#[derive(Clone, Copy, Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum TextCase {
    #[default]
    None,
    Upper,
    Lower,
    Title,
}

#[derive(Clone, Copy, Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Align {
    Left,
    #[default]
    Center,
    Right,
}

/// What text is filled with. Studio's panel makes solid fills only, and the
/// web host draws a gradient from a sidecar as white; so does this.
#[derive(Clone, Copy, Debug, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum Fill {
    Solid { color: Color, opacity: f32 },
    Gradient {},
}

#[derive(Clone, Copy, Debug, Deserialize)]
pub struct Stroke {
    pub color: Color,
    /// The outline outside the glyphs.
    pub width: f32,
}

#[derive(Clone, Copy, Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Shadow {
    pub color: Color,
    pub opacity: f32,
    pub blur: f32,
    pub offset_x: f32,
    pub offset_y: f32,
}

/// A block behind the text, its padding of the font size.
#[derive(Clone, Copy, Debug, Deserialize)]
pub struct TextBackground {
    pub fill: Fill,
    #[serde(default)]
    pub padding: crate::Pad,
}

fn one() -> f32 {
    1.0
}

/// Draws one layer over what is there.
pub fn draw(out: &mut Pixmap, layer: &Layer, faces: &[Face], logos: &[Logo]) -> Result<()> {
    match layer {
        Layer::Text(layer) => draw_text(out, layer, faces),
        Layer::Logo(layer) => draw_logo(out, layer, logos),
    }
}

/// From a layer's own coordinates, its centre at 0, to the output's.
fn place(out: &Pixmap, x: f32, y: f32, rotation: f32) -> Transform {
    Transform::from_rotate(rotation).post_translate(x * out.width() as f32, y * out.height() as f32)
}

fn draw_text(out: &mut Pixmap, layer: &TextLayer, faces: &[Face]) -> Result<()> {
    let content = in_case(&layer.text, layer.text_case);
    if content.is_empty() {
        return Ok(());
    }
    let output = out.width() as f32;
    let size = layer.font.size * output;
    let lines = content.split('\n').map(|line| text::lay_out(line, &layer.font, size, faces)).collect::<Result<Vec<_>>>()?;
    let block = lines.iter().fold(0.0, |widest: f32, line| widest.max(line.width));
    let line_height = size * layer.font.line_height;
    let count = lines.len() as f32;
    let transform = place(out, layer.x, layer.y, layer.rotation);
    let opacity = layer.opacity.clamp(0.0, 1.0);

    if let Some(TextBackground { fill: Fill::Solid { color, opacity: strength }, padding }) = layer.background {
        let height = line_height * count;
        let rect = Rect::from_ltrb(-block / 2.0 - padding.left * size, -height / 2.0 - padding.top * size, block / 2.0 + padding.right * size, height / 2.0 + padding.bottom * size);
        if let Some(rect) = rect {
            out.fill_rect(rect, &paint(Shader::SolidColor(color.with_opacity(strength * opacity)), BlendMode::SourceOver), transform, None);
        }
    }

    let glyphs: Vec<Path> = lines
        .into_iter()
        .enumerate()
        .filter_map(|(i, line)| {
            let x = match layer.align {
                Align::Left => -block / 2.0,
                Align::Center => -line.width / 2.0,
                Align::Right => block / 2.0 - line.width,
            };
            let middle = (i as f32 - (count - 1.0) / 2.0) * line_height;
            line.path?.transform(Transform::from_translate(x, middle + line.baseline).post_concat(transform))
        })
        .collect();
    let stroke = layer.stroke.filter(|stroke| stroke.width > 0.0);
    // The outline runs along the glyph's edge, half of it under the fill.
    let outline = stroke.map(|stroke| Outline { width: stroke.width * output * 2.0, line_join: LineJoin::Round, ..Default::default() });
    let reach = outline.as_ref().map_or(0.0, |outline| outline.width / 2.0) + 1.0;
    let Some(bounds) = glyphs.iter().map(Path::bounds).reduce(join) else { return Ok(()) };
    let fill = match layer.fill {
        Fill::Solid { color, opacity } => color.with_opacity(opacity),
        Fill::Gradient {} => Color::WHITE.into(),
    };
    composite(out, bounds, reach, layer.shadow, opacity, |scratch, shift| {
        if let (Some(stroke), Some(outline)) = (stroke, &outline) {
            for path in &glyphs {
                scratch.stroke_path(path, &paint_of(stroke.color.into()), outline, shift, None);
            }
        }
        for path in &glyphs {
            scratch.fill_path(path, &paint_of(fill), FillRule::Winding, shift, None);
        }
    })
}

fn draw_logo(out: &mut Pixmap, layer: &LogoLayer, logos: &[Logo]) -> Result<()> {
    let key = format!("{}:{}:{}", layer.brand, layer.variant, layer.color.as_deref().unwrap_or("original"));
    let Some(logo) = logos.iter().find(|logo| logo.key == key) else { return Ok(()) };
    let tree = usvg::Tree::from_str(&logo.svg, &usvg::Options::default(), &usvg::Resolvers::default())?;
    let width = layer.size * out.width() as f32;
    let height = width / if logo.aspect > 0.0 { logo.aspect } else { 1.0 };
    // The mark whole and centred in its box, as an SVG image is.
    let scale = (width / tree.size().width()).min(height / tree.size().height());
    let mark = Transform::from_translate(-tree.size().width() / 2.0, -tree.size().height() / 2.0).post_scale(scale, scale).post_concat(place(out, layer.x, layer.y, layer.rotation));
    let Some(bounds) = tree.size().to_rect(0.0, 0.0).and_then(|rect| rect.transform(mark)) else { return Ok(()) };
    composite(out, bounds, 1.0, layer.shadow, layer.opacity.clamp(0.0, 1.0), |scratch, shift| {
        resvg::render(&tree, mark.post_concat(shift), &mut scratch.as_mut());
        if let Some(color) = logo.color {
            tint(scratch, color.into());
        }
    })
}

/// Draws on a scratch surface over `bounds` and as much as `reach` around
/// them, then puts its shadow and itself on the output: the shadow falls from
/// the finished shape, and the opacity is the whole layer's.
fn composite(out: &mut Pixmap, bounds: Rect, reach: f32, shadow: Option<Shadow>, opacity: f32, draw: impl FnOnce(&mut Pixmap, Transform)) -> Result<()> {
    let output = out.width() as f32;
    // Canvas's `shadowBlur` is twice the blur's standard deviation.
    let sigma = shadow.map_or(0.0, |shadow| shadow.blur * output / 2.0);
    let reach = reach + sigma * 3.0;
    let offset = shadow.map_or((0.0, 0.0), |shadow| (shadow.offset_x * output, shadow.offset_y * output));
    // Only what shows: a layer may be far larger than the output.
    let left = (bounds.left() - reach).max(-reach - offset.0.max(0.0)).floor();
    let top = (bounds.top() - reach).max(-reach - offset.1.max(0.0)).floor();
    let right = (bounds.right() + reach).min(output + reach - offset.0.min(0.0)).ceil();
    let bottom = (bounds.bottom() + reach).min(out.height() as f32 + reach - offset.1.min(0.0)).ceil();
    let Some(area) = IntRect::from_ltrb(left as i32, top as i32, right as i32, bottom as i32) else { return Ok(()) };
    let mut scratch = Pixmap::new(area.width(), area.height()).ok_or("a layer is too large")?;
    draw(&mut scratch, Transform::from_translate(-left, -top));
    if let Some(shadow) = shadow {
        let fallen = cast(&scratch, sigma, shadow.color.with_opacity(shadow.opacity));
        let at = Transform::from_translate(left + offset.0, top + offset.1);
        out.draw_pixmap(0, 0, fallen.as_ref(), &PixmapPaint { opacity, quality: FilterQuality::Bilinear, ..Default::default() }, at, None);
    }
    out.draw_pixmap(area.x(), area.y(), scratch.as_ref(), &PixmapPaint { opacity, ..Default::default() }, Transform::identity(), None);
    Ok(())
}

/// The shape's alpha, blurred, in the shadow's colour.
fn cast(shape: &Pixmap, sigma: f32, color: resvg::tiny_skia::Color) -> Pixmap {
    let alpha = shape.pixels().iter().map(|pixel| pixel.alpha()).collect();
    let mut alpha = image::GrayImage::from_raw(shape.width(), shape.height(), alpha).expect("one byte a pixel");
    if sigma > 0.0 {
        alpha = image::imageops::fast_blur(&alpha, sigma);
    }
    let mut shadow = shape.clone();
    for (pixel, alpha) in shadow.pixels_mut().iter_mut().zip(alpha.iter()) {
        *pixel = faded(color, *alpha);
    }
    shadow
}

/// Draws the shape again in one colour, keeping its alpha.
fn tint(shape: &mut Pixmap, color: resvg::tiny_skia::Color) {
    for pixel in shape.pixels_mut() {
        *pixel = faded(color, pixel.alpha());
    }
}

fn faded(mut color: resvg::tiny_skia::Color, alpha: u8) -> PremultipliedColorU8 {
    color.apply_opacity(f32::from(alpha) / 255.0);
    color.premultiply().to_color_u8()
}

fn paint_of(color: resvg::tiny_skia::Color) -> resvg::tiny_skia::Paint<'static> {
    paint(Shader::SolidColor(color), BlendMode::SourceOver)
}

fn join(a: Rect, b: Rect) -> Rect {
    Rect::from_ltrb(a.left().min(b.left()), a.top().min(b.top()), a.right().max(b.right()), a.bottom().max(b.bottom())).unwrap_or(a)
}

fn in_case(text: &str, case: TextCase) -> String {
    match case {
        TextCase::None => text.to_owned(),
        TextCase::Upper => text.to_uppercase(),
        TextCase::Lower => text.to_lowercase(),
        TextCase::Title => {
            let mut start = true;
            let capital = |c: char| {
                let first = std::mem::replace(&mut start, c.is_whitespace()) && !c.is_whitespace();
                if first { c.to_uppercase().collect::<String>() } else { c.to_string() }
            };
            text.chars().map(capital).collect()
        }
    }
}
