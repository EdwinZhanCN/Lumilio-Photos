//! The Assets wall's bridge (D12): the List reads rows lazily, so only the
//! rows on screen cross into TSX. Tiles are numbered in load order; the app
//! keeps the browse item of each tile.
use nsh_core::prelude::*;
use timeline_core::{Grid, Item};

#[native_module("lumilio-timeline")]
fn native(registry: &mut Registry) {
    registry.class::<Timeline>();
}

/// Justified rows and group headers over the loaded tiles, with selection.
#[class]
pub struct Timeline {
    grid: Grid,
    /// A running drag: its anchor and its current end.
    drag: Option<(usize, usize)>,
    /// The last tile toggled, where a shift-click range starts.
    anchor: Option<usize>,
}

#[class]
impl Timeline {
    /// An empty wall at a container width.
    pub fn new(width: f64) -> Self {
        Self { grid: Grid::new(width as f32), drag: None, anchor: None }
    }

    /// Items: group headers and rows.
    #[getter]
    pub fn length(&self) -> u32 {
        self.grid.items.len() as u32
    }

    /// Loaded tiles.
    #[getter]
    pub fn tiles(&self) -> u32 {
        self.grid.tiles.len() as u32
    }

    /// Re-packs at a new width; false when the width did not change.
    pub fn resize(&mut self, width: f64) -> bool {
        self.grid.set_width(width as f32)
    }

    /// Adds tiles (width / height) to the last group or a new one, its rows
    /// at `scale` times the target height (1 for the wall, 1.5 for the best
    /// matches); returns the first item that changed.
    pub fn append(&mut self, same_group: bool, header: bool, ratios: Vec<f64>, scale: f64) -> u32 {
        let ratios: Vec<f32> = ratios.into_iter().map(|r| r as f32).collect();
        self.grid.append_scaled(same_group, header, &ratios, scale as f32) as u32
    }

    /// The target row height at the current width (web/'s createResponsiveConfig).
    pub fn target_height(&self) -> f64 {
        timeline_core::target_height(self.grid.width()) as f64
    }

    /// The container width the rows are packed to.
    #[getter]
    pub fn width(&self) -> f64 {
        self.grid.width() as f64
    }

    /// Forgets every tile (a new query or sort).
    pub fn clear(&mut self) {
        self.grid.clear();
        self.drag = None;
        self.anchor = None;
    }

    /// Height, kind (0 header, 1 row), the group or first tile, then for a
    /// row each tile's width.
    pub fn at(&self, index: u32) -> Vec<f64> {
        let i = index as usize;
        let Some(item) = self.grid.items.get(i) else {
            return vec![];
        };
        let h = self.grid.heights[i] as f64;
        match item {
            Item::Header(group) => vec![h, 0.0, *group as f64],
            Item::Row(range) => {
                let mut row = vec![h, 1.0, range.start as f64];
                row.extend(self.grid.tiles[range.clone()].iter().map(|t| t.width as f64));
                row
            }
        }
    }

    /// The item holding a tile (for scrolling to it), or -1.
    pub fn row_of(&self, tile: u32) -> i32 {
        self.grid.row_of(tile as usize).map_or(-1, |r| r as i32)
    }

    /// The row with the tile at a fraction of the loaded tiles.
    pub fn scrub(&self, fraction: f64) -> u32 {
        self.grid.scrub(fraction as f32).unwrap_or_default() as u32
    }

    /// Starts or extends a drag from row `index`; returns the selected count.
    pub fn drag(&mut self, index: u32, x: f64, y: f64, begin: bool) -> u32 {
        if let Some(end) = self.grid.hit_relative(index as usize, x as f32, y as f32) {
            let mut start = end;
            if let Some((anchor, previous)) = self.drag {
                self.grid.select(anchor, previous, false);
                if !begin {
                    start = anchor;
                }
            }
            self.grid.select(start, end, true);
            self.drag = Some((start, end));
            self.anchor = Some(end);
        }
        self.grid.selected_count() as u32
    }

    /// Ends a drag: its tiles stay selected.
    pub fn release(&mut self) {
        self.drag = None;
    }

    /// Toggles one tile, or with `extend` selects the range from the last
    /// toggled tile (shift-click); returns the selected count.
    pub fn toggle(&mut self, tile: u32, extend: bool) -> u32 {
        let tile = tile as usize;
        if tile < self.grid.selected.len() {
            match (extend, self.anchor) {
                (true, Some(anchor)) => self.grid.select(anchor, tile, true),
                _ => {
                    let value = !self.grid.selected[tile];
                    self.grid.select(tile, tile, value);
                }
            }
            self.anchor = Some(tile);
            self.drag = None;
        }
        self.grid.selected_count() as u32
    }

    /// Whether a tile is selected.
    pub fn selected(&self, tile: u32) -> bool {
        self.grid.selected.get(tile as usize).copied().unwrap_or(false)
    }

    /// Selected tiles in load order.
    pub fn selection(&self) -> Vec<u32> {
        self.grid.selected_tiles().into_iter().map(|t| t as u32).collect()
    }

    /// Deselects every tile; returns 0, the new count.
    pub fn clear_selection(&mut self) -> u32 {
        let len = self.grid.selected.len();
        if len > 0 {
            self.grid.select(0, len - 1, false);
        }
        self.drag = None;
        self.anchor = None;
        0
    }
}
