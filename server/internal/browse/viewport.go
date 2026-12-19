package browse

import "errors"

// Viewport is the optional map bounds of a map-points request: all four or
// none.
type Viewport struct{ South, North, West, East *float64 }

// Validate checks the viewport: all four bounds or none, latitudes ordered
// within +-90, longitudes within +-180 (west above east crosses the
// antimeridian). A refusal is ErrInvalid (legacy: assetbrowse viewport).
func (v Viewport) Validate() error {
	bounds := []*float64{v.South, v.North, v.West, v.East}
	present := 0
	for _, b := range bounds {
		if b != nil {
			present++
		}
	}
	if present == 0 {
		return nil
	}
	if present != len(bounds) {
		return invalidViewport(errors.New("south, north, west, and east must be provided together"))
	}
	south, north, west, east := *v.South, *v.North, *v.West, *v.East
	if south < -90 || south > 90 || north < -90 || north > 90 || south > north {
		return invalidViewport(errors.New("latitude bounds must satisfy -90 <= south <= north <= 90"))
	}
	if west < -180 || west > 180 || east < -180 || east > 180 {
		return invalidViewport(errors.New("longitude bounds must be between -180 and 180"))
	}
	return nil
}

func invalidViewport(cause error) error { return invalidf("%v", cause) }
