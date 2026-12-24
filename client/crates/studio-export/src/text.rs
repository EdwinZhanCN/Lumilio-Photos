//! Text as outlines: shaped with the bundled faces, never the system's, so a
//! composition is the same on every machine.
use crate::{Error, Font, Result};
use resvg::tiny_skia::{Path, PathBuilder};
use rustybuzz::{UnicodeBuffer, ttf_parser};

/// A font file for a family's weight and style.
#[derive(Clone, Debug)]
pub struct Face {
    pub family: String,
    pub weight: u16,
    pub italic: bool,
    /// The TrueType or OpenType file.
    data: Vec<u8>,
}

impl Face {
    /// `file` is a WOFF2, TrueType or OpenType font.
    pub fn new(family: String, weight: u16, italic: bool, file: Vec<u8>) -> Result<Self> {
        let data = if file.starts_with(b"wOF2") { wuff::decompress_woff2(&file).map_err(|error| -> Error { format!("{family} {weight}: {error:?}").into() })? } else { file };
        ttf_parser::Face::parse(&data, 0).map_err(|error| format!("{family} {weight}: {error}"))?;
        Ok(Self { family, weight, italic, data })
    }

    fn shaper(&self) -> rustybuzz::Face<'_> {
        rustybuzz::Face::from_slice(&self.data, 0).expect("parsed when made")
    }
}

/// One line, its start at x 0 and its middle at y 0 once moved by `baseline`.
pub struct Line {
    pub path: Option<Path>,
    /// Every glyph's advance and the letter spacing after it.
    pub width: f32,
    /// Where the baseline lies under the line's middle.
    pub baseline: f32,
}

/// Lays `text` out at `size` pixels in the font's face. A character the face
/// lacks is drawn in the first of the others that has it.
pub fn lay_out(text: &str, font: &Font, size: f32, faces: &[Face]) -> Result<Line> {
    let distance = |face: &Face| (face.family != font.family, face.italic != font.italic, face.weight.abs_diff(font.weight));
    let mut order: Vec<&Face> = faces.iter().collect();
    order.sort_by_key(|face| distance(face));
    let shapers: Vec<_> = order.iter().map(|face| face.shaper()).collect();
    let first = shapers.first().ok_or("no font to draw text in")?;
    let face_of = |c: char| shapers.iter().position(|face| face.glyph_index(c).is_some()).unwrap_or(0);

    let mut outline = Outline { path: PathBuilder::new(), scale: 0.0, x: 0.0, y: 0.0 };
    let mut width = 0.0;
    for (index, run) in runs(text, face_of) {
        let face = &shapers[index];
        let scale = size / face.units_per_em() as f32;
        let mut buffer = UnicodeBuffer::new();
        buffer.push_str(run);
        // Letters set apart do not join, as in CSS.
        let ligatures = u32::from(font.tracking == 0.0);
        let features = [b"liga", b"clig"].map(|tag| rustybuzz::Feature::new(ttf_parser::Tag::from_bytes(tag), ligatures, ..));
        let shaped = rustybuzz::shape(face, &features, buffer);
        for (glyph, position) in shaped.glyph_infos().iter().zip(shaped.glyph_positions()) {
            outline.scale = scale;
            outline.x = width + position.x_offset as f32 * scale;
            outline.y = -position.y_offset as f32 * scale;
            face.outline_glyph(ttf_parser::GlyphId(glyph.glyph_id as u16), &mut outline);
            width += position.x_advance as f32 * scale + font.tracking * size;
        }
    }
    // The middle of the em box, as a canvas's `textBaseline = "middle"`: the
    // typographic ascent and descent, made to add up to the font size.
    let ascent = f32::from(first.typographic_ascender().unwrap_or(first.ascender()));
    let descent = -f32::from(first.typographic_descender().unwrap_or(first.descender()));
    let baseline = (ascent - descent) / (ascent + descent) * size / 2.0;
    Ok(Line { path: outline.path.finish(), width, baseline })
}

/// Splits `text` where the face its characters are drawn in changes.
fn runs(text: &str, face_of: impl Fn(char) -> usize) -> Vec<(usize, &str)> {
    let mut runs: Vec<(usize, &str)> = vec![];
    let mut start = 0;
    for (at, c) in text.char_indices() {
        let end = at + c.len_utf8();
        let face = face_of(c);
        match runs.last_mut() {
            // A space stays with what it follows.
            Some((last, run)) if *last == face || c.is_whitespace() => *run = &text[start..end],
            _ => {
                start = at;
                runs.push((face, &text[at..end]));
            }
        }
    }
    runs
}

/// Collects glyph outlines, font units up, as a path, pixels down.
struct Outline {
    path: PathBuilder,
    scale: f32,
    x: f32,
    y: f32,
}

impl Outline {
    fn at(&self, x: f32, y: f32) -> (f32, f32) {
        (self.x + x * self.scale, self.y - y * self.scale)
    }
}

impl ttf_parser::OutlineBuilder for Outline {
    fn move_to(&mut self, x: f32, y: f32) {
        let (x, y) = self.at(x, y);
        self.path.move_to(x, y);
    }

    fn line_to(&mut self, x: f32, y: f32) {
        let (x, y) = self.at(x, y);
        self.path.line_to(x, y);
    }

    fn quad_to(&mut self, x1: f32, y1: f32, x: f32, y: f32) {
        let ((x1, y1), (x, y)) = (self.at(x1, y1), self.at(x, y));
        self.path.quad_to(x1, y1, x, y);
    }

    fn curve_to(&mut self, x1: f32, y1: f32, x2: f32, y2: f32, x: f32, y: f32) {
        let ((x1, y1), (x2, y2), (x, y)) = (self.at(x1, y1), self.at(x2, y2), self.at(x, y));
        self.path.cubic_to(x1, y1, x2, y2, x, y);
    }

    fn close(&mut self) {
        self.path.close();
    }
}
