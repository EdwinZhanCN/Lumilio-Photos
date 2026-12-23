//! Studio's export and preview sampling for native apps: what the web host
//! answers as `studio.export` and `studio.sample`, from the same requests.
use nsh_core::prelude::*;
use serde::{Deserialize, de::DeserializeOwned};
use std::collections::HashSet;
use studio_export::{Edit, Face, Layer, Logo, Rect};

#[native_module("lumilio-studio")]
fn native(registry: &mut Registry) {
    registry.module::<StudioRender>();
}

/// The families that draw what a layer's own lacks: Latin, then Han.
const FALLBACKS: [&str; 2] = ["Inter", "Noto Sans SC"];
/// The long edge a preview is sampled at.
const SAMPLE_EDGE: u32 = 960;

#[derive(Deserialize)]
struct ExportRequest {
    url: String,
    #[serde(rename = "type")]
    media_type: String,
    quality: f32,
    #[serde(default)]
    logos: Vec<Logo>,
    #[serde(default)]
    fonts: Vec<FontFile>,
    #[serde(flatten)]
    edit: Edit,
}

#[derive(Deserialize)]
struct FontFile {
    family: String,
    weight: u16,
    style: String,
    url: String,
}

#[derive(Deserialize)]
struct SampleRequest {
    url: String,
    regions: Vec<Rect>,
    #[serde(flatten)]
    edit: Edit,
}

/// Draws Studio's edits at full size.
#[module]
pub struct StudioRender;

#[module]
impl StudioRender {
    /// Develops the photo at the request's `url` and saves it at `path`;
    /// resolves with the file's size. `request` is JSON, the web host's
    /// `studio.export` options.
    pub async fn export(request: String, path: String) -> Result<f64, String> {
        let request: ExportRequest = parse(&request)?;
        let families: HashSet<&str> = request.edit.layers.iter().filter_map(|layer| if let Layer::Text(text) = layer { Some(text.font.family.as_str()) } else { None }).collect();
        let mut fonts = vec![];
        for font in &request.fonts {
            if !families.is_empty() && (families.contains(font.family.as_str()) || FALLBACKS.contains(&font.family.as_str())) {
                fonts.push((font.family.clone(), font.weight, font.style == "italic", load(&font.url).await?));
            }
        }
        let source = load(&request.url).await?;
        blocking(move || {
            let faces = fonts.into_iter().map(|(family, weight, italic, file)| Face::new(family, weight, italic, file)).collect::<studio_export::Result<Vec<_>>>()?;
            let file = studio_export::export(&source, &request.edit, &faces, &request.logos, request.media_type.parse()?, request.quality)?;
            std::fs::write(&path, &file).map_err(|error| format!("{path}: {error}"))?;
            Ok(file.len() as f64)
        })
        .await
        .map_err(|error| error.to_string())?
        .map_err(|error: studio_export::Error| error.to_string())
    }

    /// How bright the developed preview is under each region, 0 to 1.
    /// `request` is JSON, the web host's `studio.sample` options.
    pub async fn sample(request: String) -> Result<Vec<f64>, String> {
        let SampleRequest { url, regions, edit } = parse(&request)?;
        let source = load(&url).await?;
        let edit = Edit { max_edge: SAMPLE_EDGE, ..edit };
        blocking(move || studio_export::sample(&source, &edit, &regions).map_err(|error| error.to_string())).await.map_err(|error| error.to_string())?
    }
}

fn parse<T: DeserializeOwned>(request: &str) -> Result<T, String> {
    serde_json::from_str(request).map_err(|error| format!("Studio request: {error}"))
}

/// The bytes at a URL: the Server's, or a file of the app's.
async fn load(url: &str) -> Result<Vec<u8>, String> {
    let response = fetch(url).await?;
    if !response.ok() {
        return Err(format!("source: {}", response.status()));
    }
    Ok(response.body)
}
