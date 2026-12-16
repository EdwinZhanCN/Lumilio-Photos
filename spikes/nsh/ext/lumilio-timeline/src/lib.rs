//! Lazy bridge for the Phase 0 list. Only requested rows cross into TSX.
use nsh_core::prelude::*;
use timeline_core::{Grid, Item};

#[native_module("lumilio-timeline")]
fn native(registry: &mut Registry) {
    registry.class::<Timeline>();
}

/// Synthetic timeline with lazy row access and a drag selection.
#[class]
pub struct Timeline {
    grid: Grid,
    drag: Option<(usize, usize)>,
}

#[class]
impl Timeline {
    /// Pack count synthetic assets at the supplied viewport width.
    pub fn new(count: u32, width: u32) -> Self {
        Self {
            grid: Grid::fixture(count as usize, width),
            drag: None,
        }
    }

    /// Item count including date headers.
    #[getter]
    pub fn length(&self) -> u32 {
        self.grid.items.len() as u32
    }

    /// Sticky month and day indices.
    pub fn headers(&self) -> Vec<u32> {
        self.grid.headers.iter().map(|&i| i as u32).collect()
    }

    /// Return the row containing the asset at a fraction of the timeline.
    pub fn scrub(&self, fraction: f64) -> u32 {
        self.grid.scrub(fraction as f32).unwrap_or_default() as u32
    }

    /// Start or extend a drag and return the number of selected assets.
    pub fn drag(&mut self, index: u32, x: f64, y: f64, begin: bool) -> u32 {
        let hit = self.grid.hit_relative(index as usize, x as f32, y as f32);
        if let Some(end) = hit {
            let mut start = end;
            if let Some((anchor, previous)) = self.drag {
                self.grid.select(anchor, previous, false);
                if !begin {
                    start = anchor;
                }
            }
            self.grid.select(start, end, true);
            self.drag = Some((start, end));
        }
        self.drag.map_or(0, |(a, b)| (a.abs_diff(b) + 1) as u32)
    }

    /// Check selection by absolute asset index.
    pub fn selected(&self, index: u32) -> bool {
        self.grid.selected.get(index as usize).copied().unwrap_or(false)
    }

    /// Height, kind (month/day/row), first index, then tile widths.
    pub fn at(&self, index: u32) -> Vec<f64> {
        let i = index as usize;
        let Some(item) = self.grid.items.get(i) else {
            return vec![];
        };
        let h = self.grid.heights[i] as f64;
        match item {
            Item::Month(m) => vec![h, 0.0, *m as f64],
            Item::Day(d) => vec![h, 1.0, *d as f64],
            Item::Row(range) => {
                let mut row = vec![h, 2.0, range.start as f64];
                row.extend(self.grid.tiles[range.clone()].iter().map(|t| t.width as f64));
                row
            }
        }
    }
}
