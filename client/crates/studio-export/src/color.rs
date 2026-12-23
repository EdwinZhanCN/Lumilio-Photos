//! CSS colours, as the edit holds them.
use resvg::tiny_skia;
use serde::{Deserialize, Deserializer, de::Error};
use std::str::FromStr;

/// A CSS colour (`#rrggbb`, `rgba(…)`, `transparent`).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Color(tiny_skia::Color);

impl Color {
    pub const WHITE: Self = Self(tiny_skia::Color::WHITE);
    pub const BLACK: Self = Self(tiny_skia::Color::BLACK);

    /// Its opacity times `opacity`.
    pub(crate) fn with_opacity(self, opacity: f32) -> tiny_skia::Color {
        let mut color = self.0;
        color.apply_opacity(opacity);
        color
    }
}

impl From<Color> for tiny_skia::Color {
    fn from(color: Color) -> Self {
        color.0
    }
}

impl<'de> Deserialize<'de> for Color {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let text = String::deserialize(deserializer)?;
        let c = svgtypes::Color::from_str(&text).map_err(D::Error::custom)?;
        Ok(Self(tiny_skia::Color::from_rgba8(c.red, c.green, c.blue, c.alpha)))
    }
}
