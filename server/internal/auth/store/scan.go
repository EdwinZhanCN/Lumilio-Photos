package store

import (
	"errors"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// userRow is the users row every user read of queries.sql returns: the
// generated row types of SelectUserByID, SelectUserByUsername,
// SelectOldestActiveAdmin and ListUsers have its fields, in its order, and
// convert to it.
type userRow = selectUserByIDRow

func toUser(r userRow) auth.User {
	u := auth.User{
		ID:                     auth.UserID(r.UserID),
		Username:               r.Username,
		PasswordHash:           r.Password,
		IsActive:               r.IsActive == 1,
		DisplayName:            r.DisplayName,
		Role:                   auth.NormalizeRole(r.Role),
		WebAuthnHandle:         r.WebauthnUserHandle,
		AuthVersion:            r.AuthVersion,
		PasswordChangeRequired: r.PasswordChangeRequired == 1,
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
	}
	if r.LastLogin.Valid {
		u.LastLogin = r.LastLogin.Time
	}
	return u
}

// oneUser reads a user row of a :one query: no row is not found, not an error.
func oneUser(r userRow, err error) (auth.User, bool, error) {
	if errors.Is(err, db.ErrNoRows) {
		return auth.User{}, false, nil
	}
	if err != nil {
		return auth.User{}, false, err
	}
	return toUser(r), true, nil
}

func userByID(q db.Query, id auth.UserID) (auth.User, bool, error) {
	return oneUser(selectUserByID(q, selectUserByIDParams{UserID: int64(id)}))
}

func userByUsername(q db.Query, name string) (auth.User, bool, error) {
	r, err := selectUserByUsername(q, selectUserByUsernameParams{Username: name})
	return oneUser(userRow(r), err)
}

func oldestActiveAdmin(q db.Query) (auth.User, bool, error) {
	r, err := selectOldestActiveAdmin(q)
	return oneUser(userRow(r), err)
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// bump advances a user's auth_version and returns the user as it then is: the
// version every proof, challenge and refresh row is checked against.
func bump(tx db.Tx, id auth.UserID) (auth.User, error) {
	res, err := bumpAuthVersion(tx, bumpAuthVersionParams{UserID: int64(id), UpdatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return auth.User{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return auth.User{}, auth.ErrUserNotFound
	}
	u, found, err := userByID(tx, id)
	if err != nil {
		return auth.User{}, err
	}
	if !found {
		return auth.User{}, auth.ErrUserNotFound
	}
	return u, nil
}
