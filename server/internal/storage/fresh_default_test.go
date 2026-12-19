package storage_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/storage"
)

func TestDecideFreshDefault(t *testing.T) {
	for _, c := range []struct {
		name string
		f    storage.FreshFacts
		want error
	}{
		{"none", storage.FreshFacts{}, nil},
		{"primary", storage.FreshFacts{Primaries: 1}, storage.ErrPrimaryRepositoryExists},
		{"child", storage.FreshFacts{Children: 1}, storage.ErrStorageLocationInUse},
		{"pending", storage.FreshFacts{Pending: 1}, storage.ErrRepositoryBusy},
		{"primary and child", storage.FreshFacts{Primaries: 1, Children: 2}, storage.ErrPrimaryRepositoryExists},
		{"primary and pending", storage.FreshFacts{Primaries: 1, Pending: 1}, storage.ErrPrimaryRepositoryExists},
		{"child and pending", storage.FreshFacts{Children: 1, Pending: 1}, storage.ErrStorageLocationInUse},
		{"all", storage.FreshFacts{Primaries: 3, Children: 3, Pending: 3}, storage.ErrPrimaryRepositoryExists},
	} {
		got := storage.DecideFreshDefault(c.f)
		if c.want == nil && got != nil || c.want != nil && !errors.Is(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
