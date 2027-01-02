package sidecar

import (
	"errors"
	"testing"
	"time"
)

func TestReadStudioEdit(t *testing.T) {
	const reset = `"exposure":0,"rotation":0,"flipHorizontal":false`
	for _, c := range []struct {
		name, record string
		edited       bool
	}{
		{"a slider", `{"adjustments":{"exposure":0.5,"rotation":0}}`, true},
		{"a flip", `{"adjustments":{"flipHorizontal":true}}`, true},
		{"a crop", `{"adjustments":{` + reset + `,"crop":{"x":0,"y":0,"width":1,"height":1}}}`, true},
		{"a layer", `{"adjustments":{` + reset + `},"layers":[{"id":"t"}]}`, true},
		{"a frame", `{"adjustments":{` + reset + `},"canvas":{"vignette":0.2}}`, true},
		{"all reset", `{"adjustments":{` + reset + `,"crop":null},"layers":[],"canvas":null}`, false},
		{"nothing", `{}`, false},
	} {
		if _, edited, err := ReadStudioEdit([]byte(c.record)); err != nil || edited != c.edited {
			t.Errorf("%s: edited %v, %v", c.name, edited, err)
		}
	}
	at, _, err := ReadStudioEdit([]byte(`{"updated_at":"2026-05-26T10:00:00Z"}`))
	if err != nil || !at.Equal(time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("saved at %v, %v", at, err)
	}
	if _, _, err := ReadStudioEdit([]byte(`{`)); !errors.Is(err, ErrFormat) {
		t.Errorf("a broken record: %v", err)
	}
}
