package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/wait"
)

// closedCatalog has registration closed and answers no write: one that got
// past the first check would panic on the embedded nil interface.
type closedCatalog struct{ fakeCatalog }

func (*closedCatalog) RegistrationOpen(wait.Deadline) (bool, error) { return false, nil }

// racedCatalog had registration open when it was asked and closed when it was
// written.
type racedCatalog struct{ fakeCatalog }

func (*racedCatalog) RegistrationOpen(wait.Deadline) (bool, error) { return true, nil }
func (*racedCatalog) Register(wait.Deadline, store.Registration) (store.Registered, error) {
	return store.Registered{}, auth.ErrRegistrationClosed
}

func TestRegisterIsRefusedWhileClosed(t *testing.T) {
	closed, clk := newService(t, &closedCatalog{})
	// Refused before the request is judged: a malformed one learns no more.
	for _, name := range []string{"bob", "!"} {
		if _, err := closed.Register(deadline(clk), name, "Correct-Horse-7"); !errors.Is(err, auth.ErrRegistrationClosed) {
			t.Errorf("%q: %v", name, err)
		}
	}
	raced, clk := newService(t, &racedCatalog{})
	if _, err := raced.Register(deadline(clk), "bob", "Correct-Horse-7"); !errors.Is(err, auth.ErrRegistrationClosed) {
		t.Errorf("raced: %v", err)
	}
	if _, err := raced.Register(deadline(clk), "!", "Correct-Horse-7"); !errors.Is(err, auth.ErrInvalidUsernameFormat) {
		t.Errorf("open, malformed: %v", err)
	}
}
