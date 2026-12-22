package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/wait"
)

// closedCatalog has accounts and answers no write: a registration that got
// past the first check would panic on the embedded nil interface.
type closedCatalog struct{ fakeCatalog }

func (*closedCatalog) Accounts(wait.Deadline) (int64, error) { return 1, nil }

// racedCatalog had no account when it was asked and one when it was written.
type racedCatalog struct{ fakeCatalog }

func (*racedCatalog) Accounts(wait.Deadline) (int64, error) { return 0, nil }
func (*racedCatalog) RegisterPublic(wait.Deadline, store.Registration) (store.Registered, error) {
	return store.Registered{}, auth.ErrRegistrationClosed
}

func TestRegisterIsClosedOnceThereIsAnAccount(t *testing.T) {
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
