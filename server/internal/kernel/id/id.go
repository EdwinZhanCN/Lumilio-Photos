// Package id holds the identifier value and the source of new ones.
//
// An ID is a UUID. Its one text form is the lower-case hyphenated one
// (DESIGN 4.2); Parse is the one reader of an identifier from outside and
// accepts every spelling github.com/google/uuid accepts (amendment 403), so
// every spelling the old server served is still served. No other package
// names the uuid library.
package id

import (
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
)

// ID is an identifier. The zero value is the nil UUID and is not a valid
// identifier of anything; IsZero reports it.
type ID struct{ u uuid.UUID }

// Parse reads an identifier from outside: exactly what uuid.Parse accepts
// (the 36-character form, 32 hex digits, braces, "urn:uuid:", either case).
// The result prints as the lower-case hyphenated form.
func Parse(s string) (ID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return ID{}, err
	}
	return ID{u: u}, nil
}

// String is the lower-case hyphenated form.
func (i ID) String() string { return i.u.String() }

// IsZero reports the nil UUID.
func (i ID) IsZero() bool { return i.u == uuid.Nil }

// Hex is the 32 lower-case hex digits, the form of a problem instance.
func (i ID) Hex() string { return hex.EncodeToString(i.u[:]) }

// MarshalText makes an ID a JSON string in its one form.
func (i ID) MarshalText() ([]byte, error) { return []byte(i.u.String()), nil }

// UnmarshalText reads through Parse. An empty text is an error.
func (i *ID) UnmarshalText(text []byte) error {
	if i == nil {
		return errors.New("id: nil receiver")
	}
	v, err := Parse(string(text))
	if err != nil {
		return err
	}
	*i = v
	return nil
}

// Source makes new identifiers. A catalog transaction, a unit and a test are
// handed one; none of them reaches for randomness itself.
type Source interface {
	New() ID
}

// Random is the source of the running server: random (version 4) UUIDs. It is
// safe for concurrent use.
func Random() Source { return random{} }

type random struct{}

func (random) New() ID {
	u, err := uuid.NewRandom()
	if err != nil {
		// A system without randomness cannot make an identifier; there is
		// no conservative value to return.
		panic("id: no randomness: " + err.Error())
	}
	return ID{u: u}
}

// Sequence is the deterministic source of tests: 00000000-0000-4000-8000-000000000001,
// then ...0002, and so on (to 2^56-1). It is not safe for concurrent use.
type Sequence struct{ n uint64 }

// Nth is the n-th identifier of a Sequence (n starts at 1; Nth(0) is the
// zero ID). Distinct n give distinct IDs, and none is IsZero for n > 0.
func Nth(n uint64) ID {
	if n == 0 {
		return ID{}
	}
	var u uuid.UUID
	u[6] = 0x40 // version 4
	u[8] = 0x80 // variant
	for k := 0; k < 7; k++ {
		u[15-k] = byte(n >> (8 * k))
	}
	return ID{u: u}
}

// New returns the next identifier of the sequence.
func (s *Sequence) New() ID {
	s.n++
	return Nth(s.n)
}
