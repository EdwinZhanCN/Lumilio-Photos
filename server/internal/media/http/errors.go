package http

import "errors"

var (
	errVariant = errors.New("variant is not web or original")
	errNoIDs   = errors.New("asset_ids is required")
)
