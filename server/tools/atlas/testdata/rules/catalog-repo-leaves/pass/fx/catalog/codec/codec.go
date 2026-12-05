package codec

import (
	"fx/base/strs"
)

// Text is a column codec.
type Text string

// Clean trims a value.
func Clean(t Text) Text { return Text(strs.Trim(string(t))) }
