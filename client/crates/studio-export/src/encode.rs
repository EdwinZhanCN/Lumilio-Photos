//! The finished picture as a file, with the original's EXIF where the format
//! has a place for it.
use crate::{Error, Result};
use image::{ExtendedColorType, ImageEncoder, codecs::jpeg::JpegEncoder, codecs::png::PngEncoder};
use resvg::tiny_skia::Pixmap;
use std::str::FromStr;

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Format {
    Jpeg,
    Png,
    Webp,
}

/// From a media type.
impl FromStr for Format {
    type Err = Error;

    fn from_str(media_type: &str) -> Result<Self> {
        match media_type {
            "image/jpeg" => Ok(Self::Jpeg),
            "image/png" => Ok(Self::Png),
            "image/webp" => Ok(Self::Webp),
            other => Err(format!("cannot export {other}").into()),
        }
    }
}

pub fn encode(picture: Pixmap, format: Format, quality: f32, exif: Option<Vec<u8>>) -> Result<Vec<u8>> {
    let (width, height) = (picture.width(), picture.height());
    let exif = exif.filter(|_| format != Format::Png).and_then(|tiff| correct_exif(tiff, width, height));
    let mut file = vec![];
    match format {
        Format::Jpeg => {
            // Clear corners come out black: premultiplied colour is that.
            let rgb: Vec<u8> = picture.pixels().iter().flat_map(|pixel| [pixel.red(), pixel.green(), pixel.blue()]).collect();
            let mut encoder = JpegEncoder::new_with_quality(&mut file, (quality * 100.0).round().clamp(1.0, 100.0) as u8);
            if let Some(exif) = exif {
                encoder.set_exif_metadata(exif)?;
            }
            encoder.write_image(&rgb, width, height, ExtendedColorType::Rgb8)?;
        }
        Format::Png => PngEncoder::new(&mut file).write_image(&picture.take_demultiplied(), width, height, ExtendedColorType::Rgba8)?,
        Format::Webp => {
            let rgba = picture.take_demultiplied();
            let encoded = webp::Encoder::from_rgba(&rgba, width, height).encode_simple(false, quality.clamp(0.0, 1.0) * 100.0);
            let encoded = encoded.map_err(|error| format!("WebP: {error:?} ({width} × {height})"))?;
            file = match exif {
                Some(exif) => webp_with_exif(&encoded, &exif, width, height),
                None => encoded.to_vec(),
            };
        }
    }
    Ok(file)
}

/// The original's EXIF made true of the export: Orientation 1, for the turn is
/// in the pixels; the export's own dimensions; and no thumbnail (IFD1), which
/// would show the photo before the edit. `None` when it cannot be read.
fn correct_exif(mut tiff: Vec<u8>, width: u32, height: u32) -> Option<Vec<u8>> {
    let little = match tiff.get(..2)? {
        b"II" => true,
        b"MM" => false,
        _ => return None,
    };
    let ifd0 = read(&tiff, 4, 4, little)? as usize;
    let mut exif_ifd = None;
    let entries = |tiff: &[u8], ifd: usize| Some((0..read(tiff, ifd, 2, little)? as usize).map(move |i| ifd + 2 + i * 12));
    let mut end = ifd0 + 2;
    for entry in entries(&tiff, ifd0)? {
        match read(&tiff, entry, 2, little)? {
            0x0112 => set_value(&mut tiff, entry, 1, little)?,
            0x8769 => exif_ifd = Some(read(&tiff, entry + 8, 4, little)? as usize),
            _ => {}
        }
        end = entry + 12;
    }
    tiff.get_mut(end..end + 4)?.fill(0);
    if let Some(ifd) = exif_ifd {
        for entry in entries(&tiff, ifd)? {
            match read(&tiff, entry, 2, little)? {
                0xa002 => set_value(&mut tiff, entry, width, little)?,
                0xa003 => set_value(&mut tiff, entry, height, little)?,
                _ => {}
            }
        }
    }
    Some(tiff)
}

fn read(tiff: &[u8], at: usize, size: usize, little: bool) -> Option<u32> {
    let bytes = tiff.get(at..at.checked_add(size)?)?;
    let shift = |value: u32, byte: &u8| value << 8 | u32::from(*byte);
    Some(if little { bytes.iter().rev().fold(0, shift) } else { bytes.iter().fold(0, shift) })
}

/// Sets the value of an entry that holds one SHORT or LONG.
fn set_value(tiff: &mut [u8], entry: usize, value: u32, little: bool) -> Option<()> {
    let size = match read(tiff, entry + 2, 2, little)? {
        3 => 2,
        4 => 4,
        _ => return Some(()),
    };
    let bytes = if little { value.to_le_bytes() } else { (value << (32 - 8 * size)).to_be_bytes() };
    tiff.get_mut(entry + 8..entry + 8 + size)?.copy_from_slice(&bytes[..size]);
    Some(())
}

/// Adds an `EXIF` chunk to a WebP, which needs the extended header (`VP8X`)
/// with the EXIF flag and the picture's size; a simple file gains one.
fn webp_with_exif(webp: &[u8], tiff: &[u8], width: u32, height: u32) -> Vec<u8> {
    const EXIF: u8 = 0x08;
    const ALPHA: u8 = 0x10;
    let mut body = webp[12..].to_vec();
    if body.starts_with(b"VP8X") {
        body[8] |= EXIF;
    } else {
        // A lossless file holds its alpha in itself, and the header says so.
        let flags = if body.starts_with(b"VP8L") { EXIF | ALPHA } else { EXIF };
        let mut header = b"VP8X\x0a\0\0\0".to_vec();
        header.extend([flags, 0, 0, 0]);
        header.extend(&(width - 1).to_le_bytes()[..3]);
        header.extend(&(height - 1).to_le_bytes()[..3]);
        body.splice(0..0, header);
    }
    body.extend(b"EXIF");
    body.extend((tiff.len() as u32).to_le_bytes());
    body.extend(tiff);
    body.resize(body.len().next_multiple_of(2), 0);
    let mut file = b"RIFF".to_vec();
    file.extend((body.len() as u32 + 4).to_le_bytes());
    file.extend(b"WEBP");
    file.extend(body);
    file
}
