// Package compose is auth-svc's transactions over several units (DESIGN 6.3
// rule B, amendment 233): the profile and the administrator's PATCH of a user,
// which write the users row of auth/store and the avatar row of asset/store in
// one transaction, the user reads that join the avatar to the users row, and the
// public registration, which the setting of settings/store opens and closes. It
// has no schema and writes no SQL of its own.
package compose

import (
	"errors"
	"strings"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	settingsstore "lumilio.dev/server/internal/settings/store"
)

// The refusals of an avatar, as asset/store gives them.
var (
	ErrAvatarInvalid  = assetstore.ErrAvatarInvalid
	ErrAvatarNotPhoto = assetstore.ErrAvatarNotPhoto
)

// View is a user as an answer shows it: the row and the avatar Asset.
type View struct {
	User auth.User
	// Avatar is the avatar Asset, "" for none.
	Avatar string
}

// Found is a View lookup that says whether there was a user.
type Found struct {
	View  View
	Found bool
}

// AvatarEdit is the avatar half of a PATCH. The zero value leaves the avatar as
// it is; Set with a blank Raw clears it (legacy: normalizeOptionalString).
type AvatarEdit struct {
	Set bool
	Raw string
}

// Profiles is the compositions of the users row and the avatar.
type Profiles struct{}

var (
	users   = store.Users{}
	avatars = assetstore.Avatars{}
)

// Registrations is the registration anyone may send.
type Registrations struct{}

// Open reads whether a registration would be admitted (auth.RegistrationOpen).
func (Registrations) Open() db.Read[bool] { return registrationOpen }

func registrationOpen(q db.Query) (bool, error) {
	n, err := users.Count()(q)
	if err != nil {
		return false, err
	}
	opened, err := settingsstore.Settings{}.RegistrationOpen()(q)
	if err != nil {
		return false, err
	}
	return auth.RegistrationOpen(n, opened), nil
}

// Register is store.Users.Register while registration is open, else
// auth.ErrRegistrationClosed. Both facts are read in the transaction that
// inserts, so of two concurrent first registrations one is refused, and none
// passes once the administrator's close has committed.
func (Registrations) Register(p store.Registration) db.Write[store.Registered] {
	return func(tx db.Tx) (store.Registered, error) {
		open, err := registrationOpen(tx)
		if err != nil {
			return store.Registered{}, err
		}
		if !open {
			return store.Registered{}, auth.RefuseClosedRegister()
		}
		return users.Register(p)(tx)
	}
}

func viewOf(q db.Query, u auth.User) (View, error) {
	aid, ok, err := avatars.Of(q, u.ID)
	if err != nil {
		return View{}, err
	}
	v := View{User: u}
	if ok {
		v.Avatar = aid.String()
	}
	return v, nil
}

// View reads a user and the avatar, Found false when there is no such user.
func (Profiles) View(user auth.UserID) db.Read[Found] {
	return func(q db.Query) (Found, error) {
		f, err := users.Lookup(user)(q)
		if err != nil || !f.Found {
			return Found{}, err
		}
		v, err := viewOf(q, f.User)
		return Found{View: v, Found: true}, err
	}
}

// ViewOf adds the avatar to a user the caller already read.
func (Profiles) ViewOf(u auth.User) db.Read[View] {
	return func(q db.Query) (View, error) { return viewOf(q, u) }
}

// setAvatar applies an AvatarEdit inside the caller's transaction.
func setAvatar(tx db.Tx, user auth.UserID, e AvatarEdit) error {
	if !e.Set {
		return nil
	}
	raw := strings.TrimSpace(e.Raw)
	if raw == "" {
		return avatars.Clear(tx, user)
	}
	aid, err := id.Parse(raw)
	if err != nil {
		return ErrAvatarInvalid
	}
	return avatars.Set(tx, user, aid)
}

// UpdateOwn is the own-profile PATCH: the display name (nil leaves it, a blank
// one clears it) and the avatar, in one transaction. The user's updated_at
// moves even for an empty PATCH, as the old UPDATE did.
func (Profiles) UpdateOwn(user auth.UserID, displayName *string, avatar AvatarEdit) db.Write[View] {
	return func(tx db.Tx) (View, error) {
		cur, err := users.ByID(user)(tx)
		if err != nil {
			return View{}, err
		}
		name := cur.DisplayName
		if displayName != nil {
			if name, err = auth.NormalizeDisplayName(*displayName); err != nil {
				return View{}, err
			}
		}
		if err := setAvatar(tx, user, avatar); err != nil {
			return View{}, err
		}
		u, err := users.UpdateDisplayName(user, name)(tx)
		if err != nil {
			return View{}, err
		}
		return viewOf(tx, u)
	}
}

// AdminUpdate is the administrator's PATCH of a user, in one transaction and in
// the old order (legacy: server/internal/auth/users.go:197-271, DESIGN 6.3,
// amendment 456): the avatar is applied first and its refusal becomes the
// edit's AvatarRefusal, which auth.DecideAdminUpdate answers after the actor,
// the target and the name formats and before the username and the last-admin
// guard; any refusal rolls the transaction back, the avatar row with it.
func (Profiles) AdminUpdate(actor, target auth.UserID, edit auth.UserEdit, avatar AvatarEdit) db.Write[View] {
	return func(tx db.Tx) (View, error) {
		if err := setAvatar(tx, target, avatar); err != nil {
			if !errors.Is(err, ErrAvatarInvalid) && !errors.Is(err, ErrAvatarNotPhoto) {
				return View{}, err
			}
			edit.AvatarRefusal = err
		}
		u, err := store.AdminUpdateTx(tx, actor, target, edit)
		if err != nil {
			return View{}, err
		}
		return viewOf(tx, u)
	}
}
