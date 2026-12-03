package rich

import (
	"fx/other/x"
)

// State reaches another group's code, so it is no leaf.
type State struct{ Clock x.Clock }
