package asset

import "strings"

// Colors are the few colours a picture is drawn in before its thumbnail
// exists: the average of the whole and of its top and bottom thirds, upright.
// Each is "#rrggbb" in sRGB.
type Colors struct{ Average, Top, Bottom string }

// Column is the text the catalog keeps: the three colours in their order.
func (c Colors) Column() string { return c.Average + c.Top + c.Bottom }

// colorLength is the length of one "#rrggbb".
const colorLength = 7

// ParseColors reads a column; nil for NULL and for a text that is no three
// colours.
func ParseColors(column *string) *Colors {
	if column == nil || len(*column) != 3*colorLength {
		return nil
	}
	s := *column
	c := Colors{Average: s[:colorLength], Top: s[colorLength : 2*colorLength], Bottom: s[2*colorLength:]}
	for _, v := range []string{c.Average, c.Top, c.Bottom} {
		if v[0] != '#' || strings.Trim(v[1:], "0123456789abcdef") != "" {
			return nil
		}
	}
	return &c
}
