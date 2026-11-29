package trash

import (
	"errors"
	"testing"

	"server/internal/storage"
)

func TestClaimsAreAllOrNothingAndRefuseBusy(t *testing.T) {
	var c claims
	release, err := c.claim("a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.claim("b", "c"); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("overlapping claim = %v, want busy", err)
	}
	if c.holds("c") {
		t.Fatal("a refused claim kept one of its keys")
	}
	release()
	release() // idempotent
	again, err := c.claim("a", "b", "c")
	if err != nil {
		t.Fatalf("claim after release = %v", err)
	}
	again()
	if c.holds("a") || c.holds("b") || c.holds("c") {
		t.Fatal("released keys are still held")
	}
}
