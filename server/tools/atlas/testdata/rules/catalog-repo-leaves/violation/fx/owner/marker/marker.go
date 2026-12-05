package marker

import (
	"fx/base/strs"
	"fx/owner/vocab"
)

// Config is stored by the catalog and read from disk by the owner.
type Config struct {
	Role vocab.Role
	Name string
}

// Normalize trims the name.
func (c Config) Normalize() Config { c.Name = strs.Trim(c.Name); return c }
