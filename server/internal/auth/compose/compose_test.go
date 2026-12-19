package compose_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

type world struct {
	t          *testing.T
	d          *catalogtest.DB
	admin, bob auth.User
	repo       id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema)
	w := &world{t: t, d: d}
	reg := func(name string) auth.User {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User
	}
	w.admin, w.bob = reg("admin"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	repo, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.repo = repo.ID
	return w
}

func (w *world) photo(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var out assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		out, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo, Name: name, Type: typ})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert: %v", err)
	}
	return out
}

func str(s string) *string { return &s }

var profiles compose.Profiles

func TestUpdateOwnProfile(t *testing.T) {
	w := newWorld(t)
	pic := w.photo(w.bob.ID, "me.jpg", asset.Photo)
	song := w.photo(w.bob.ID, "song.mp3", asset.Audio)

	v, err := catalogtest.Write(t, w.d, profiles.UpdateOwn(w.bob.ID, str("  Bob B  "), compose.AvatarEdit{Set: true, Raw: pic.Asset.String()}))
	if err != nil {
		t.Fatal(err)
	}
	if v.User.DisplayName != "Bob B" || v.Avatar != pic.Asset.String() {
		t.Fatalf("view = %+v", v)
	}

	// An empty PATCH changes nothing but the stamp (DESIGN 13, Storage).
	stamped := v.User.UpdatedAt
	w.d.SetNow(stamped.Add(time.Hour))
	prev := v
	v, err = catalogtest.Write(t, w.d, profiles.UpdateOwn(w.bob.ID, nil, compose.AvatarEdit{}))
	if err != nil || v.User.DisplayName != "Bob B" || v.Avatar != pic.Asset.String() {
		t.Fatalf("empty PATCH: %+v, %v", v, err)
	}
	if !v.User.UpdatedAt.Equal(stamped.Add(time.Hour)) || !v.User.UpdatedAt.After(prev.User.UpdatedAt) {
		t.Fatalf("updated_at = %v, want %v", v.User.UpdatedAt, stamped.Add(time.Hour))
	}

	// A refusal leaves the name and the avatar as they were.
	for name, c := range map[string]struct {
		avatar compose.AvatarEdit
		want   error
	}{
		"not an id":   {compose.AvatarEdit{Set: true, Raw: "nope"}, compose.ErrAvatarInvalid},
		"no asset":    {compose.AvatarEdit{Set: true, Raw: id.Nth(99).String()}, compose.ErrAvatarInvalid},
		"not a photo": {compose.AvatarEdit{Set: true, Raw: song.Asset.String()}, compose.ErrAvatarNotPhoto},
	} {
		if _, err := catalogtest.Write(t, w.d, profiles.UpdateOwn(w.bob.ID, str("Changed"), c.avatar)); !errors.Is(err, c.want) {
			t.Fatalf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if _, err := catalogtest.Write(t, w.d, profiles.UpdateOwn(w.bob.ID, str("bad\x07name"), compose.AvatarEdit{})); !errors.Is(err, auth.ErrInvalidDisplayName) {
		t.Fatalf("control character: %v", err)
	}
	got, err := catalogtest.Read(t, w.d, profiles.View(w.bob.ID))
	if err != nil || !got.Found || got.View.User.DisplayName != "Bob B" || got.View.Avatar != pic.Asset.String() {
		t.Fatalf("after refusals: %+v, %v", got, err)
	}

	// A blank avatar clears it; a blank name shows as the username.
	v, err = catalogtest.Write(t, w.d, profiles.UpdateOwn(w.bob.ID, str(" "), compose.AvatarEdit{Set: true, Raw: " "}))
	if err != nil || v.Avatar != "" || v.User.ShownName() != "bob" {
		t.Fatalf("cleared: %+v, %v", v, err)
	}
}

func TestAdminUpdate(t *testing.T) {
	w := newWorld(t)
	pic := w.photo(w.admin.ID, "a.jpg", asset.Photo)

	v, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.admin.ID, w.bob.ID,
		auth.UserEdit{DisplayName: str("Robert")}, compose.AvatarEdit{Set: true, Raw: pic.Asset.String()}))
	if err != nil || v.User.DisplayName != "Robert" || v.Avatar != pic.Asset.String() {
		t.Fatalf("admin update: %+v, %v", v, err)
	}
	// The avatar's refusal rolls the row back.
	if _, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.admin.ID, w.bob.ID,
		auth.UserEdit{DisplayName: str("Other")}, compose.AvatarEdit{Set: true, Raw: "nope"})); !errors.Is(err, compose.ErrAvatarInvalid) {
		t.Fatalf("bad avatar: %v", err)
	}
	got, _ := catalogtest.Read(t, w.d, profiles.View(w.bob.ID))
	if got.View.User.DisplayName != "Robert" {
		t.Fatalf("rolled back row = %+v", got)
	}
	// The avatar is decided before the username, the last-admin guard and
	// nothing else but the actor, the target and the name formats (amendment 456).
	bad := compose.AvatarEdit{Set: true, Raw: "nope"}
	off0 := false
	for name, c := range map[string]struct {
		target auth.UserID
		edit   auth.UserEdit
		want   error
	}{
		"taken username": {w.bob.ID, auth.UserEdit{Username: str("admin")}, compose.ErrAvatarInvalid},
		"last admin":     {w.admin.ID, auth.UserEdit{IsActive: &off0}, compose.ErrAvatarInvalid},
		"unknown target": {auth.UserID(777), auth.UserEdit{}, auth.ErrUserNotFound},
		"malformed name": {w.bob.ID, auth.UserEdit{Username: str("a b")}, auth.ErrInvalidUsernameFormat},
	} {
		if _, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.admin.ID, c.target, c.edit, bad)); !errors.Is(err, c.want) {
			t.Fatalf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	// A valid avatar with a taken username: the username's refusal, and the
	// avatar stays as it was.
	other := w.photo(w.admin.ID, "b.jpg", asset.Photo)
	if _, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.admin.ID, w.bob.ID,
		auth.UserEdit{Username: str("admin")}, compose.AvatarEdit{Set: true, Raw: other.Asset.String()})); !errors.Is(err, auth.ErrUserAlreadyExists) {
		t.Fatalf("taken with valid avatar: %v", err)
	}
	got, _ = catalogtest.Read(t, w.d, profiles.View(w.bob.ID))
	if got.View.Avatar != pic.Asset.String() || got.View.User.Username != "bob" {
		t.Fatalf("after taken username: %+v", got)
	}
	// A user who is not an administrator changes nobody.
	if _, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.bob.ID, w.admin.ID, auth.UserEdit{DisplayName: str("x")}, compose.AvatarEdit{})); !errors.Is(err, auth.ErrInsufficientPermissions) {
		t.Fatalf("non-admin: %v", err)
	}
	// The last active administrator cannot be disabled.
	off := false
	if _, err := catalogtest.Write(t, w.d, profiles.AdminUpdate(w.admin.ID, w.admin.ID, auth.UserEdit{IsActive: &off}, compose.AvatarEdit{})); !errors.Is(err, auth.ErrCannotDisableLastAdmin) {
		t.Fatalf("last admin: %v", err)
	}
}
