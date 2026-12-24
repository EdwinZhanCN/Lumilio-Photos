//! The photo: decoded as a browser shows it, cut, scaled, turned, developed.
use crate::{Edit, Rect, Result};
use image::{
    DynamicImage, ImageDecoder, ImageReader, RgbaImage,
    imageops::{self, FilterType},
};
use moxcms::{ColorProfile, DataColorSpace, Layout, TransformOptions};
use std::io::Cursor;

pub struct Photo {
    pub pixels: RgbaImage,
    /// The file's EXIF (its TIFF data).
    pub exif: Option<Vec<u8>>,
}

/// Decodes a file to upright sRGB pixels, as a browser's `createImageBitmap`
/// does: turned by its EXIF orientation, converted from its colour profile.
pub fn decode(source: &[u8]) -> Result<Photo> {
    let mut reader = ImageReader::new(Cursor::new(source)).with_guessed_format()?;
    // The library's own originals: a photo's size is no reason to refuse it.
    reader.no_limits();
    let mut decoder = reader.into_decoder()?;
    let orientation = decoder.orientation()?;
    let profile = decoder.icc_profile()?;
    let exif = decoder.exif_metadata()?;
    let mut image = DynamicImage::from_decoder(decoder)?;
    image.apply_orientation(orientation);
    let mut pixels = image.into_rgba8();
    if let Some(profile) = profile {
        to_srgb(&mut pixels, &profile);
    }
    Ok(Photo { pixels, exif })
}

/// A profile that cannot be read, or is not of RGB colours, is left out, as
/// browsers do.
fn to_srgb(pixels: &mut RgbaImage, profile: &[u8]) {
    let Ok(profile) = ColorProfile::new_from_slice(profile) else { return };
    if profile.color_space != DataColorSpace::Rgb {
        return;
    }
    let Ok(transform) = profile.create_transform_8bit(Layout::Rgba, &ColorProfile::new_srgb(), Layout::Rgba, TransformOptions::default()) else { return };
    let row = pixels.width() as usize * 4;
    let mut converted = vec![0; row];
    for line in pixels.chunks_exact_mut(row) {
        if transform.transform(line, &mut converted).is_ok() {
            line.copy_from_slice(&converted);
        }
    }
}

/// Cuts `crop` (in the photo's pixels) out of the photo, scales it to the
/// edit's long edge, flips and turns it, and develops it.
pub fn develop(photo: RgbaImage, edit: &Edit, crop: Option<Rect>) -> Result<RgbaImage> {
    let (width, height) = photo.dimensions();
    let mut photo = match crop {
        None => photo,
        Some(crop) => {
            let start = |at: f64, size: u32| at.round().clamp(0.0, f64::from(size - 1)) as u32;
            let (x, y) = (start(crop.x, width), start(crop.y, height));
            let length = |length: f64, room: u32| length.round().clamp(1.0, f64::from(room)) as u32;
            imageops::crop_imm(&photo, x, y, length(crop.width, width - x), length(crop.height, height - y)).to_image()
        }
    };
    let long = photo.width().max(photo.height());
    if edit.max_edge > 0 && long > edit.max_edge {
        let scaled = |edge: u32| (f64::from(edge) * f64::from(edit.max_edge) / f64::from(long)).round().max(1.0) as u32;
        photo = imageops::resize(&photo, scaled(photo.width()), scaled(photo.height()), FilterType::Triangle);
    }
    if edit.flip_horizontal {
        imageops::flip_horizontal_in_place(&mut photo);
    }
    if edit.flip_vertical {
        imageops::flip_vertical_in_place(&mut photo);
    }
    photo = match edit.rotation.rem_euclid(360) {
        0 => photo,
        90 => imageops::rotate90(&photo),
        180 => imageops::rotate180(&photo),
        270 => imageops::rotate270(&photo),
        other => return Err(format!("a photo turns in quarters, not by {other}°").into()),
    };
    let (width, height) = photo.dimensions();
    let developed = studio_core::develop(&photo, width as usize, &edit.adjustments.into());
    Ok(RgbaImage::from_raw(width, height, developed).expect("develop keeps the size"))
}
