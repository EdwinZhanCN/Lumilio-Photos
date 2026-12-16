//! Phase 0 grid model. Synthetic dates use 28 days per month to make
//! scrub targets deterministic, independent of locale and time zone.
use std::ops::Range;

#[derive(Clone, Debug)]
pub enum Item {
    Month(usize),
    Day(usize),
    Row(Range<usize>),
}

pub struct Tile {
    pub left: f32,
    pub width: f32,
    pub item: usize,
}

pub struct Grid {
    pub items: Vec<Item>,
    pub tiles: Vec<Tile>,
    pub headers: Vec<usize>,
    pub heights: Vec<f32>,
    pub selected: Vec<bool>,
}

impl Grid {
    pub fn fixture(count: usize, width: u32) -> Self {
        let ratios = [1.5, 0.75, 1.0, 4.0 / 3.0, 0.666667, 1.777778];
        let width = width.max(300) as f32;
        let target = if width < 640.0 {
            140.0
        } else if width < 1024.0 {
            180.0
        } else {
            220.0
        };
        let mut grid = Self {
            items: vec![],
            tiles: Vec::with_capacity(count),
            headers: vec![],
            heights: vec![],
            selected: vec![false; count],
        };
        for (day, start) in (0..count).step_by(100).enumerate() {
            if day % 28 == 0 {
                grid.header(Item::Month(day / 28), 44.0);
            }
            grid.header(Item::Day(day), 32.0);
            let end = count.min(start + 100);
            grid.pack(start, end, width, target, |i| ratios[i % ratios.len()]);
        }
        grid
    }

    fn header(&mut self, item: Item, height: f32) {
        self.headers.push(self.items.len());
        self.items.push(item);
        self.heights.push(height);
    }

    fn pack(
        &mut self,
        mut first: usize,
        end: usize,
        width: f32,
        target: f32,
        ratio: impl Fn(usize) -> f32,
    ) {
        const GAP: f32 = 2.0;
        while first < end {
            let mut next = first + 1;
            let mut sum = ratio(first);
            let mut height = width / sum;
            while next < end && height > target {
                let candidate = (width - GAP * (next - first) as f32) / (sum + ratio(next));
                if height <= target * 1.3 && target - candidate > height - target {
                    break;
                }
                sum += ratio(next);
                height = candidate;
                next += 1;
            }
            if next == end {
                height = height.min(target);
            }
            let mut left = 0.0;
            for i in first..next {
                let width = height * ratio(i);
                self.tiles.push(Tile {
                    left,
                    width,
                    item: self.items.len(),
                });
                left += width + GAP;
            }
            self.items.push(Item::Row(first..next));
            self.heights.push(height + GAP);
            first = next;
        }
    }

    pub fn hit(&self, item: usize, x: f32) -> Option<usize> {
        let Item::Row(range) = self.items.get(item)? else {
            return None;
        };
        range.clone().find(|&i| {
            let tile = &self.tiles[i];
            x >= tile.left && x < tile.left + tile.width
        })
    }

    /// Responder coordinates stay relative to the row where the drag began.
    pub fn hit_relative(&self, mut item: usize, x: f32, mut y: f32) -> Option<usize> {
        while y < 0.0 {
            item = item.checked_sub(1)?;
            y += self.heights.get(item)?;
        }
        while y >= *self.heights.get(item)? {
            y -= self.heights[item];
            item += 1;
        }
        if y >= self.heights[item] - 2.0 {
            return None;
        }
        self.hit(item, x)
    }

    pub fn scrub(&self, fraction: f32) -> Option<usize> {
        let last = self.tiles.len().checked_sub(1)?;
        Some(self.tiles[(fraction.clamp(0.0, 1.0) * last as f32).round() as usize].item)
    }

    pub fn select(&mut self, from: usize, to: usize, value: bool) {
        if let Some(span) = self.selected.get_mut(from.min(to)..=from.max(to)) {
            span.fill(value);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_tile_is_reachable() {
        for width in [300, 639, 640, 1023, 1024, 1440] {
            let grid = Grid::fixture(100_000, width);
            assert_eq!(grid.headers.len(), 1036);
            assert_eq!(grid.tiles.len(), 100_000);
            assert_eq!(grid.items.len(), grid.heights.len());
            for (i, tile) in grid.tiles.iter().enumerate() {
                assert_eq!(grid.hit(tile.item, tile.left + tile.width / 2.0), Some(i));
                assert!(tile.left + tile.width <= width as f32 + 0.01);
                assert_eq!(grid.hit(tile.item, tile.left + tile.width + 1.0), None);
                assert_eq!(grid.scrub(i as f32 / 99999.0), Some(tile.item));
            }
            for &index in &grid.headers {
                assert_eq!(grid.hit(index, 0.0), None);
            }
        }
    }

    #[test]
    fn drag_across_rows_skips_gutters_and_headers() {
        let grid = Grid::fixture(101, 1280);
        let last = grid.tiles[99].item;
        let next = grid.tiles[100].item;
        let offset = grid.heights[last] + grid.heights[last + 1];
        assert_eq!(grid.hit_relative(last, 5.0, offset + 1.0), Some(100));
        assert_eq!(grid.hit_relative(last, 5.0, offset - 1.0), None);
        assert_eq!(grid.hit_relative(next, 5.0, -33.0), None);
        assert_eq!(grid.hit_relative(next, 5.0, 1.0 - offset), grid.hit(last, 5.0));
        assert_eq!(grid.hit_relative(next, 5.0, grid.heights[next]), None);
    }

    #[test]
    fn reverse_selection_crosses_day_and_month_headers() {
        let mut grid = Grid::fixture(2801, 1280);
        grid.select(2800, 2699, true);
        grid.select(2700, 2799, false);
        assert_eq!(grid.selected.iter().filter(|&&v| v).count(), 2);
        assert!(grid.selected[2699] && grid.selected[2800]);
        assert_eq!(Grid::fixture(0, 0).scrub(0.0), None);
    }
}
