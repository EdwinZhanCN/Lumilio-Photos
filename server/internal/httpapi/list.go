package httpapi

import (
	"encoding/json"
)

// List is a list field of a response: an empty or nil list is `[]`, never
// `null` (INV-73). huma documents it as the old `[]T` (amendment 483).
type List[T any] []T

// MarshalJSON writes nil as [].
func (l List[T]) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]T(l))
}

// Confirmed is embedded by the request of a destructive operation. A body
// without `confirm: true` is refused before the handler acts (INV-08). Its
// tag is the old field's (legacy: server/internal/api/assets/types.go:205).
type Confirmed struct {
	Confirm bool `json:"confirm" doc:"Must be true"`
}

func (c Confirmed) confirmed() bool { return c.Confirm }

type confirmer interface{ confirmed() bool }
