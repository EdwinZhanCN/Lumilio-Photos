//! The Assets wall's model (D12): groups of aspect ratios packed into
//! justified rows, with a header item per group, hit-testing, selection and
//! the scrubber. No nsh types: `ext/lumilio-timeline` bridges it to a List.
//!
//! Packing follows web/'s justified layout settings (`createResponsiveConfig`):
//! a 220 px target row (180 below 1024 px, 140 below 640 px), 2 px gaps, and a
//! row may grow up to 30 % over the target before it takes another tile. The
//! last row of a group keeps the target height instead of stretching.
use std::ops::Range;

pub const GAP: f32 = 2.0;
/// web/'s group header: `pt-4 pb-1.5` around one label line, `pt-0` first,
/// and the previous group's `mb-2` folded into the next header.
pub const FIRST_HEADER: f32 = 22.0;
pub const HEADER: f32 = 46.0;

#[derive(Clone, Debug, PartialEq)]
pub enum Item {
    /// The header of the group with this index.
    Header(usize),
    /// Tiles (global indices) packed into one row.
    Row(Range<usize>),
}

#[derive(Clone, Debug)]
pub struct Tile {
    pub left: f32,
    pub width: f32,
    pub item: usize,
}

struct Group {
    header: bool,
    /// The group's target row height over the wall's (1.5 for web/'s best
    /// matches row, 1 otherwise).
    scale: f32,
    ratios: Vec<f32>,
    /// First item and first tile of the group in the packed output.
    first_item: usize,
    first_tile: usize,
}

pub struct Grid {
    width: f32,
    groups: Vec<Group>,
    pub items: Vec<Item>,
    pub tiles: Vec<Tile>,
    pub heights: Vec<f32>,
    pub selected: Vec<bool>,
}

/// web/'s target row height for a container width.
pub fn target_height(width: f32) -> f32 {
    if width < 640.0 {
        140.0
    } else if width < 1024.0 {
        180.0
    } else {
        220.0
    }
}

impl Grid {
    pub fn new(width: f32) -> Self {
        Self { width: width.max(300.0), groups: vec![], items: vec![], tiles: vec![], heights: vec![], selected: vec![] }
    }

    pub fn width(&self) -> f32 {
        self.width
    }

    /// Re-packs every group at a new width. Returns whether anything changed.
    pub fn set_width(&mut self, width: f32) -> bool {
        let width = width.max(300.0);
        if (width - self.width).abs() < 0.5 {
            return false;
        }
        self.width = width;
        self.repack_from(0);
        true
    }

    /// Appends tiles to the group `header` names: to the last group when it is
    /// the same group (the next page of a month), otherwise as a new group.
    /// `header: false` draws no header (search results). Returns the first item
    /// that changed, for the list's splice.
    pub fn append(&mut self, same_group: bool, header: bool, ratios: &[f32]) -> usize {
        self.append_scaled(same_group, header, ratios, 1.0)
    }

    /// `append` with the group's rows at `scale` times the target height.
    pub fn append_scaled(&mut self, same_group: bool, header: bool, ratios: &[f32], scale: f32) -> usize {
        let scale = if scale.is_finite() && scale > 0.0 { scale } else { 1.0 };
        let clean = ratios.iter().map(|r| if r.is_finite() && *r > 0.0 { *r } else { 1.5 });
        self.selected.extend(std::iter::repeat_n(false, ratios.len()));
        if same_group && !self.groups.is_empty() {
            let index = self.groups.len() - 1;
            self.groups[index].ratios.extend(clean);
            self.repack_from(index)
        } else {
            let first_tile = self.tiles.len();
            self.groups.push(Group { header, scale, ratios: clean.collect(), first_item: self.items.len(), first_tile });
            self.repack_from(self.groups.len() - 1)
        }
    }

    pub fn clear(&mut self) {
        self.groups.clear();
        self.items.clear();
        self.tiles.clear();
        self.heights.clear();
        self.selected.clear();
    }

    pub fn group_count(&self) -> usize {
        self.groups.len()
    }

    /// Packs the groups from `group` on again. Returns the first item that
    /// differs from before: packing is greedy, so the rows before a group's
    /// old last row come out the same, and a list that splices from here
    /// keeps the cells (and measured heights) of every row on screen above.
    fn repack_from(&mut self, group: usize) -> usize {
        let (first_item, first_tile) = self.groups.get(group).map_or((self.items.len(), self.tiles.len()), |g| (g.first_item, g.first_tile));
        let old_items = self.items.split_off(first_item);
        let old_heights = self.heights.split_off(first_item);
        let old_tiles = self.tiles.split_off(first_tile);
        self.pack_groups_from(group);
        let same_tiles = |range: &Range<usize>| {
            range.clone().all(|i| {
                let (new, old) = (&self.tiles[i], old_tiles.get(i - first_tile));
                old.is_some_and(|old| old.left == new.left && old.width == new.width && old.item == new.item)
            })
        };
        let mut changed = first_item;
        while let (Some(new), Some(old)) = (self.items.get(changed), old_items.get(changed - first_item)) {
            let same = new == old
                && self.heights[changed] == old_heights[changed - first_item]
                && match new {
                    Item::Row(range) => same_tiles(range),
                    Item::Header(_) => true,
                };
            if !same {
                break;
            }
            changed += 1;
        }
        changed
    }

    fn pack_groups_from(&mut self, group: usize) {
        let target = target_height(self.width);
        for index in group..self.groups.len() {
            self.groups[index].first_item = self.items.len();
            self.groups[index].first_tile = self.tiles.len();
            if self.groups[index].header {
                self.items.push(Item::Header(index));
                self.heights.push(if index == 0 { FIRST_HEADER } else { HEADER });
            }
            let ratios = std::mem::take(&mut self.groups[index].ratios);
            self.pack(&ratios, target * self.groups[index].scale);
            self.groups[index].ratios = ratios;
        }
    }

    fn pack(&mut self, ratios: &[f32], target: f32) {
        let width = self.width;
        let base = self.tiles.len();
        let mut first = 0;
        while first < ratios.len() {
            let mut next = first + 1;
            let mut sum = ratios[first];
            let mut height = width / sum;
            while next < ratios.len() && height > target {
                let candidate = (width - GAP * (next - first) as f32) / (sum + ratios[next]);
                if height <= target * 1.3 && target - candidate > height - target {
                    break;
                }
                sum += ratios[next];
                height = candidate;
                next += 1;
            }
            if next == ratios.len() {
                height = height.min(target);
            }
            let mut left = 0.0;
            for ratio in &ratios[first..next] {
                let tile_width = (height * ratio).min(width - left);
                self.tiles.push(Tile { left, width: tile_width, item: self.items.len() });
                left += tile_width + GAP;
            }
            self.items.push(Item::Row(base + first..base + next));
            self.heights.push(height + GAP);
            first = next;
        }
    }

    /// The tile under `x` in row `item`.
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
        if y >= self.heights[item] - GAP {
            return None;
        }
        self.hit(item, x)
    }

    /// The row holding the tile at `fraction` of the loaded tiles.
    pub fn scrub(&self, fraction: f32) -> Option<usize> {
        let last = self.tiles.len().checked_sub(1)?;
        Some(self.tiles[(fraction.clamp(0.0, 1.0) * last as f32).round() as usize].item)
    }

    /// The row a tile is in.
    pub fn row_of(&self, tile: usize) -> Option<usize> {
        self.tiles.get(tile).map(|t| t.item)
    }

    pub fn select(&mut self, from: usize, to: usize, value: bool) {
        if let Some(span) = self.selected.get_mut(from.min(to)..=from.max(to)) {
            span.fill(value);
        }
    }

    pub fn selected_count(&self) -> usize {
        self.selected.iter().filter(|&&v| v).count()
    }

    pub fn selected_tiles(&self) -> Vec<usize> {
        self.selected.iter().enumerate().filter_map(|(i, &v)| v.then_some(i)).collect()
    }

    /// A synthetic library for tests and benchmarks: `count` tiles in groups
    /// of 2,800 (a month of 28 days of 100), with web/'s mixed aspect ratios.
    pub fn fixture(count: usize, width: u32) -> Self {
        let ratios = [1.5, 0.75, 1.0, 4.0 / 3.0, 0.666667, 1.777778];
        let mut grid = Self::new(width as f32);
        for start in (0..count).step_by(2800) {
            let end = count.min(start + 2800);
            let group: Vec<f32> = (start..end).map(|i| ratios[i % ratios.len()]).collect();
            grid.append(false, true, &group);
        }
        grid
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_tile_is_reachable_and_fits() {
        for width in [300, 639, 640, 1023, 1024, 1440] {
            let grid = Grid::fixture(20_000, width);
            assert_eq!(grid.tiles.len(), 20_000);
            assert_eq!(grid.items.len(), grid.heights.len());
            let headers = grid.items.iter().filter(|i| matches!(i, Item::Header(_))).count();
            assert_eq!(headers, 8);
            for (i, tile) in grid.tiles.iter().enumerate() {
                assert_eq!(grid.hit(tile.item, tile.left + tile.width / 2.0), Some(i));
                assert!(tile.left + tile.width <= grid.width() + 0.01);
                assert_eq!(grid.hit(tile.item, tile.left + tile.width + 1.0), None);
            }
            for (index, item) in grid.items.iter().enumerate() {
                if let Item::Header(_) = item {
                    assert_eq!(grid.hit(index, 0.0), None);
                }
            }
        }
    }

    #[test]
    fn rows_stay_within_the_tolerance_and_the_last_row_keeps_the_target() {
        let grid = Grid::fixture(2800, 1280);
        let rows: Vec<_> = grid.items.iter().enumerate().filter(|(_, i)| matches!(i, Item::Row(_))).collect();
        for (n, (index, _)) in rows.iter().enumerate() {
            let height = grid.heights[*index] - GAP;
            if n + 1 < rows.len() {
                assert!(height <= 220.0 * 1.3 + 0.01 && height >= 220.0 * 0.7, "row {n}: {height}");
            } else {
                assert!(height <= 220.0 + 0.01);
            }
        }
    }

    #[test]
    fn appending_to_the_last_group_repacks_only_that_group() {
        let mut grid = Grid::new(1280.0);
        assert_eq!(grid.append(false, true, &[1.5; 10]), 0);
        let second = grid.items.len();
        assert_eq!(grid.append(false, true, &[1.0; 3]), second);
        let before = grid.items[..second].to_vec();
        // The header stays; its one short row is the first item that changes.
        assert_eq!(grid.append(true, true, &[1.0; 40]), second + 1);
        assert_eq!(&grid.items[..second], &before[..]);
        assert_eq!(grid.tiles.len(), 53);
        assert_eq!(grid.selected.len(), 53);
        assert_eq!(grid.group_count(), 2);
        assert!(matches!(grid.items[second], Item::Header(1)));
    }

    #[test]
    fn the_next_page_of_a_month_changes_it_from_its_old_last_row() {
        let mut grid = Grid::new(1280.0);
        let ratios: Vec<f32> = (0..50).map(|i| [1.5, 0.67, 1.0, 1.78][i % 4]).collect();
        assert_eq!(grid.append(false, true, &ratios), 0);
        let last = grid.items.len() - 1;
        assert!(last > 3, "a month of several rows");
        let (items, heights) = (grid.items.clone(), grid.heights.clone());
        let widths: Vec<f32> = grid.tiles.iter().map(|t| t.width).collect();
        // The rows on screen above the old last row keep their cells.
        assert_eq!(grid.append(true, true, &ratios), last);
        assert_eq!(&grid.items[..last], &items[..last]);
        assert_eq!(&grid.heights[..last], &heights[..last]);
        let Item::Row(range) = &items[last] else { panic!("a row") };
        assert!(grid.tiles[..range.start].iter().map(|t| t.width).eq(widths[..range.start].iter().copied()));
        // A page that leaves everything already there alone reports the end.
        let end = grid.items.len();
        assert_eq!(grid.append(false, true, &[1.5; 4]), end);
    }

    #[test]
    fn a_resize_repacks_and_keeps_every_tile() {
        let mut grid = Grid::fixture(500, 1280);
        let rows = grid.items.len();
        assert!(grid.set_width(700.0));
        assert!(!grid.set_width(700.2));
        assert!(grid.items.len() > rows);
        assert_eq!(grid.tiles.len(), 500);
    }

    #[test]
    fn a_scaled_group_packs_taller_rows() {
        let mut grid = Grid::new(1280.0);
        // Three 3:2 tiles at a 330 px target (1.5 × 220) fill one row about
        // 284 px tall; the plain group after it keeps the normal height.
        grid.append_scaled(false, false, &[1.5; 3], 1.5);
        grid.append(false, false, &[1.5; 3]);
        let first = grid.heights[0] - GAP;
        let second = grid.heights[1] - GAP;
        assert!(first > 220.0 * 1.2, "{first}");
        assert!(second <= 220.0 * 1.3 + 0.01, "{second}");
    }

    #[test]
    fn groups_without_headers_and_bad_ratios() {
        let mut grid = Grid::new(1280.0);
        grid.append(false, false, &[f32::NAN, 0.0, -1.0, 2.0]);
        assert!(grid.items.iter().all(|i| matches!(i, Item::Row(_))));
        assert_eq!(grid.tiles.len(), 4);
    }

    #[test]
    fn drag_across_rows_skips_gutters_and_headers() {
        let grid = Grid::fixture(2801, 1280);
        let last = grid.tiles[2799].item;
        let next = grid.tiles[2800].item;
        // Between them: the last row's gap, then the second group's header.
        let offset = grid.heights[last] + grid.heights[last + 1];
        assert_eq!(grid.hit_relative(last, 5.0, offset + 1.0), Some(2800));
        assert_eq!(grid.hit_relative(last, 5.0, offset - 1.0), None);
        assert_eq!(grid.hit_relative(next, 5.0, -(HEADER - 1.0)), None);
        assert_eq!(grid.hit_relative(next, 5.0, 1.0 - offset), grid.hit(last, 5.0));
    }

    #[test]
    fn reverse_selection_crosses_headers() {
        let mut grid = Grid::fixture(2801, 1280);
        grid.select(2800, 2699, true);
        grid.select(2700, 2799, false);
        assert_eq!(grid.selected_count(), 2);
        assert_eq!(grid.selected_tiles(), vec![2699, 2800]);
        assert_eq!(Grid::new(0.0).scrub(0.0), None);
    }
}
