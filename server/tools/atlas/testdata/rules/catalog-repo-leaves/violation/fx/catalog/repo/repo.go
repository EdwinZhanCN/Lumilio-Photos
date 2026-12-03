package repo

import (
	"fx/catalog/codec"
	"fx/owner/marker"
	"fx/owner/rich"
	"fx/owner/vocab"
)

// Row is a generated row.
type Row struct {
	Name   codec.Text
	Role   vocab.Role
	Config marker.Config
	State  rich.State
}
