package repofs

import (
	"fmt"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// CaseMode is whether the volume folds case.
type CaseMode string

// Normalization is how the volume treats Unicode forms.
type Normalization string

// The measured values (11).
const (
	CaseSensitive   CaseMode = "sensitive"
	CaseInsensitive CaseMode = "insensitive"

	NormNone    Normalization = "none"
	NormNFC     Normalization = "nfc"
	NormNFD     Normalization = "nfd"
	NormUnknown Normalization = "unknown"
)

// VolumeRules are the case and normalization rules of a volume, measured. Its
// zero value is refused by every key function (INV-48): there is no usable
// default, because a wrong guess merges or splits keys.
type VolumeRules struct {
	Case CaseMode
	Norm Normalization
}

// Validate refuses the zero value and any unknown spelling.
func (v VolumeRules) Validate() error {
	if v.Case != CaseSensitive && v.Case != CaseInsensitive {
		return fmt.Errorf("%w: case mode %q", ErrVolumeRules, v.Case)
	}
	switch v.Norm {
	case NormNone, NormNFC, NormNFD, NormUnknown:
		return nil
	}
	return fmt.Errorf("%w: normalization %q", ErrVolumeRules, v.Norm)
}

// Equal compares both rules.
func (v VolumeRules) Equal(o VolumeRules) bool { return v == o }

func (v VolumeRules) String() string { return fmt.Sprintf("case %s, normalization %s", v.Case, v.Norm) }

// NameKey is the key of one node name: NFC (also for unknown) or NFD, then
// lower-cased when the volume folds case.
func (v VolumeRules) NameKey(name string) (string, error) {
	if err := v.Validate(); err != nil {
		return "", err
	}
	if name == "" || strings.ContainsAny(name, "/\x00") {
		return "", fmt.Errorf("%w: invalid repository node name %q", ErrPathInvalid, name)
	}
	key := name
	switch v.Norm {
	case NormNFD:
		key = norm.NFD.String(key)
	case NormNFC, NormUnknown:
		key = norm.NFC.String(key)
	case NormNone:
	}
	if v.Case == CaseInsensitive {
		key = strings.ToLower(key)
	}
	return key, nil
}

// PathKey is the key of a slash path, element by element; "" is "".
func (v VolumeRules) PathKey(relative string) (string, error) {
	if err := v.Validate(); err != nil {
		return "", err
	}
	if relative == "" {
		return "", nil
	}
	parts := strings.Split(relative, "/")
	for i, c := range parts {
		k, err := v.NameKey(c)
		if err != nil {
			return "", err
		}
		parts[i] = k
	}
	return strings.Join(parts, "/"), nil
}

// PathKey of a Path under the volume's rules.
func (v VolumeRules) Key(p Path) (string, error) { return v.PathKey(p.value) }

// ParentKey is the key of the parent directory ("" at the top).
func (v VolumeRules) ParentKey(p Path) (string, error) {
	i := strings.LastIndexByte(p.value, '/')
	if i < 0 {
		return "", v.Validate()
	}
	return v.PathKey(p.value[:i])
}
