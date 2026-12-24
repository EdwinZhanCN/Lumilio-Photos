//! `crates/studio-core` for the web host's export worker.
use serde::Deserialize;
use wasm_bindgen::prelude::*;

/// [`studio_core::Adjustments`] as the app names them.
#[derive(Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct Adjustments {
    exposure: f32,
    contrast: f32,
    highlights: f32,
    shadows: f32,
    whites: f32,
    blacks: f32,
    temperature: f32,
    tint: f32,
    vibrance: f32,
    saturation: f32,
    clarity: f32,
    sharpness: f32,
    noise_reduction: f32,
}

/// Develops `width` pixels a row of RGBA (a canvas's `ImageData`).
#[wasm_bindgen]
pub fn develop_rgba(rgba: &[u8], width: u32, adjustments: JsValue) -> Result<Vec<u8>, JsValue> {
    let a: Adjustments = serde_wasm_bindgen::from_value(adjustments)?;
    let adjustments = studio_core::Adjustments {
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
    };
    Ok(studio_core::develop(rgba, width as usize, &adjustments))
}
