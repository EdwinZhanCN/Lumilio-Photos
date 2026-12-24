package compose_test

import (
	"errors"
	"testing"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/settings"
	settingsstore "lumilio.dev/server/internal/settings/store"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// The first registration makes the administrator and closes registration, for
// a free name and a taken one alike and while the only account is disabled. The
// administrator's setting opens it to users and closes it again.
func TestRegistration(t *testing.T) {
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, placestore.Schema, settingsstore.Schema)
	reg := compose.Registrations{}
	register := func(name string) (authstore.Registered, error) {
		return catalogtest.Write(t, d, reg.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
	}
	isOpen := func(want bool) {
		t.Helper()
		if got, err := catalogtest.Read(t, d, reg.Open()); err != nil || got != want {
			t.Fatalf("open = %v %v, want %v", got, err, want)
		}
	}
	refused := func(name string, sentinel error) {
		t.Helper()
		_, err := register(name)
		var r *table.Refusal
		if !errors.Is(err, sentinel) || !errors.As(err, &r) || r.Machine != "user-account" || r.State != "(none)" || r.Event != "Register" {
			t.Fatalf("%s: %v, want %v", name, err, sentinel)
		}
	}
	var admin owner.UserID
	set := func(open bool) {
		t.Helper()
		_, err := catalogtest.Write(t, d, settingsstore.Settings{}.Update(owner.Everyone(), admin, settings.Patch{Registration: &settings.RegistrationPatch{Open: &open}}, nil))
		if err != nil {
			t.Fatal(err)
		}
	}

	isOpen(true)
	first, err := register("alex")
	if err != nil || !first.BootstrapAdmin || first.User.Role != auth.RoleAdmin {
		t.Fatalf("first: %+v %v", first, err)
	}
	admin = first.User.ID
	isOpen(false)
	refused("bob", auth.ErrRegistrationClosed)
	refused("alex", auth.ErrRegistrationClosed)
	if _, err := catalogtest.Write(t, d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec("UPDATE users SET is_active = 0")
		return struct{}{}, err
	})); err != nil {
		t.Fatal(err)
	}
	refused("bob", auth.ErrRegistrationClosed)

	set(true)
	isOpen(true)
	second, err := register("bob")
	if err != nil || second.BootstrapAdmin || second.User.Role != auth.RoleUser {
		t.Fatalf("second: %+v %v", second, err)
	}
	refused("bob", auth.ErrUserAlreadyExists)
	set(false)
	isOpen(false)
	refused("carol", auth.ErrRegistrationClosed)
}
