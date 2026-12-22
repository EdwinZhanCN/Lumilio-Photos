package store

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// Users is the only writer of users: machine user-account (DESIGN 5.4).
// Every function that changes a state of the account asks the table of
// auth.AcctTable through the decision functions of internal/auth first.
type Users struct{}

// ByID reads a user, auth.ErrUserNotFound when there is none.
func (Users) ByID(id auth.UserID) db.Read[auth.User] {
	return func(q db.Query) (auth.User, error) {
		u, found, err := userByID(q, id)
		if err != nil {
			return auth.User{}, err
		}
		if !found {
			return auth.User{}, auth.ErrUserNotFound
		}
		return u, nil
	}
}

// Found is a user lookup that says whether there was one.
type Found struct {
	User  auth.User
	Found bool
}

// Lookup reads a user by id and says whether it exists.
func (Users) Lookup(id auth.UserID) db.Read[Found] {
	return func(q db.Query) (Found, error) {
		u, found, err := userByID(q, id)
		return Found{User: u, Found: found}, err
	}
}

// ByUsername reads a user by the username a login or a lookup presents,
// lower-cased and trimmed (auth.LookupUsername).
func (Users) ByUsername(name string) db.Read[Found] {
	return func(q db.Query) (Found, error) {
		u, found, err := userByUsername(q, auth.LookupUsername(name))
		return Found{User: u, Found: found}, err
	}
}

// Count is the number of accounts, active or not.
func (Users) Count() db.Read[int64] {
	return func(q db.Query) (int64, error) {
		r, err := countUsers(q)
		return r.Count, err
	}
}

// Page is a page of users, newest first, and the total.
type Page struct {
	Users []auth.User
	Total int64
}

// List is a page of users ordered `created_at DESC, user_id DESC`.
//
// The asset and album counts of the admin list join tables of later units;
// they are `internal/auth/compose` (amendment 233).
func (Users) List(limit, offset int) db.Read[Page] {
	return func(q db.Query) (Page, error) {
		total, err := countUsers(q)
		if err != nil {
			return Page{}, err
		}
		page := Page{Total: total.Count}
		rows, err := listUsers(q, listUsersParams{Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return Page{}, err
		}
		for _, r := range rows {
			page.Users = append(page.Users, toUser(userRow(r)))
		}
		return page, nil
	}
}

// OldestActiveAdmin is the break-glass target when no name is given.
func (Users) OldestActiveAdmin() db.Read[Found] {
	return func(q db.Query) (Found, error) {
		u, found, err := oldestActiveAdmin(q)
		return Found{User: u, Found: found}, err
	}
}

// Registration is the account a registration creates.
type Registration struct {
	Username     string // already auth.NormalizeUsername'd
	PasswordHash string
	UserHandle   []byte
}

// Registered is the created account and whether it is the bootstrap admin.
type Registered struct {
	User           auth.User
	BootstrapAdmin bool
}

// Register creates an account, `(none)` x Register of user-account
// (amendment 507): a username another row has is the cell's refusal
// auth.ErrUserAlreadyExists, read in the same transaction; otherwise the
// account is inserted in the state the cell names, and the first account of
// the catalog is the admin (`auth.DecideRegistrationRole`).
//
// The old registration also set the Host Owner on every unowned repository in
// this transaction; that is a follower trigger on users declared by
// storage-core (DESIGN 6.3 form A, amendment 425), so nothing here names a
// repository.
func (Users) Register(p Registration) db.Write[Registered] {
	return func(tx db.Tx) (Registered, error) {
		_, taken, err := userByUsername(tx, p.Username)
		if err != nil {
			return Registered{}, err
		}
		to, err := auth.DecideRegister(taken)
		if err != nil {
			return Registered{}, err
		}
		active, flagged, err := auth.AccountColumns(to)
		if err != nil {
			return Registered{}, err
		}
		n, err := countUsers(tx)
		if err != nil {
			return Registered{}, err
		}
		role := auth.DecideRegistrationRole(n.Count)
		uid, err := insertUser(tx, insertUserParams{
			Username: p.Username, Password: p.PasswordHash, DisplayName: p.Username, Role: string(role),
			WebauthnUserHandle: p.UserHandle, CreatedAt: db.TimeOf(tx.Now()),
			IsActive: b2i(active), PasswordChangeRequired: b2i(flagged),
		})
		if err != nil {
			return Registered{}, err
		}
		u, found, err := userByID(tx, auth.UserID(uid))
		if err != nil {
			return Registered{}, err
		}
		if !found || u.State() != to {
			return Registered{}, fmt.Errorf("auth: user-account: (none) x Register wrote an account that is not %s", to)
		}
		return Registered{User: u, BootstrapAdmin: role == auth.RoleAdmin}, nil
	}
}

// RegisterPublic is Register for a request that proves nothing about its
// sender: it makes the catalog's first account, its administrator, and is
// refused with auth.ErrRegistrationClosed once there is one. The count is read
// in the transaction that inserts, so of two concurrent first registrations
// one is refused.
func (u Users) RegisterPublic(p Registration) db.Write[Registered] {
	return func(tx db.Tx) (Registered, error) {
		n, err := countUsers(tx)
		if err != nil {
			return Registered{}, err
		}
		if _, err := auth.DecidePublicRegister(n.Count); err != nil {
			return Registered{}, err
		}
		return u.Register(p)(tx)
	}
}

// RecordLogin sets last_login to the transaction's instant (`Login`,
// active -> active, which changes no state) and returns the user.
func (Users) RecordLogin(id auth.UserID) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		if err := recordLogin(tx, recordLoginParams{UserID: int64(id), LastLogin: db.TimeOf(tx.Now())}); err != nil {
			return auth.User{}, err
		}
		u, found, err := userByID(tx, id)
		if err == nil && !found {
			err = auth.ErrUserNotFound
		}
		return u, err
	}
}

// UpdateDisplayName is the own-profile PATCH's share of the users row; the
// avatar half is a row of asset-core written by `internal/auth/compose`. The
// name is already auth.NormalizeDisplayName'd.
func (Users) UpdateDisplayName(id auth.UserID, displayName string) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		res, err := updateDisplayName(tx, updateDisplayNameParams{UserID: int64(id), DisplayName: displayName, UpdatedAt: db.TimeOf(tx.Now())})
		if err != nil {
			return auth.User{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return auth.User{}, auth.ErrUserNotFound
		}
		u, _, err := userByID(tx, id)
		return u, err
	}
}

// AdminUpdate is the admin PATCH of a user's username, display name, role and
// is_active, decided by auth.DecideAdminUpdate in the same transaction that
// counts the active admins, so two concurrent demotions cannot both pass the
// last-admin guard. The avatar of the PATCH is written by
// `internal/auth/compose`, which calls this function with its tx; its verdict
// comes in edit.AvatarRefusal and is decided in the same order as the rest
// (after the formats, before the username and last-admin checks; amendment
// 456).
func (Users) AdminUpdate(actor, target auth.UserID, edit auth.UserEdit) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		return AdminUpdateTx(tx, actor, target, edit)
	}
}

// AdminUpdateTx is AdminUpdate inside the caller's transaction (rule B of 6.3).
func AdminUpdateTx(tx db.Tx, actor, target auth.UserID, edit auth.UserEdit) (auth.User, error) {
	f := auth.AdminUpdateFacts{Edit: edit}
	var err error
	if f.Actor, f.ActorFound, err = userByID(tx, actor); err != nil {
		return auth.User{}, err
	}
	if f.Target, f.TargetFound, err = userByID(tx, target); err != nil {
		return auth.User{}, err
	}
	if edit.Username != nil {
		if name, nerr := auth.NormalizeUsername(*edit.Username); nerr == nil {
			other, taken, err := userByUsername(tx, name)
			if err != nil {
				return auth.User{}, err
			}
			f.UsernameTaken, f.UsernameTakenBy = taken, other.ID
		}
	}
	admins, err := countActiveAdmins(tx)
	if err != nil {
		return auth.User{}, err
	}
	f.ActiveAdmins = admins.Count
	plan, err := auth.DecideAdminUpdate(f)
	if err != nil {
		return auth.User{}, err
	}
	err = adminUpdateUser(tx, adminUpdateUserParams{
		UserID: int64(target), Username: plan.Username, DisplayName: plan.DisplayName, Role: string(plan.Role),
		IsActive: b2i(plan.IsActive), UpdatedAt: db.TimeOf(tx.Now()),
	})
	if err != nil {
		return auth.User{}, err
	}
	return derivedAgain(tx, target, plan.To)
}

// derivedAgain reads the account a write left and holds it to the state the
// cell named (DESIGN 5.2 item 7, amendment 442).
func derivedAgain(tx db.Tx, id auth.UserID, to auth.AcctState) (auth.User, error) {
	u, found, err := userByID(tx, id)
	if err != nil {
		return auth.User{}, err
	}
	if got := accountStateOf(found, u); got != to {
		return auth.User{}, fmt.Errorf("auth: user-account: the write left the account %s, not %s", got, to)
	}
	return u, nil
}

func accountStateOf(found bool, u auth.User) auth.AcctState {
	if !found {
		return auth.AcctNone
	}
	return u.State()
}

// PasswordChange is a user changing their own password. VerifiedHash is the
// stored hash the caller compared the current password with; the write is
// refused when the stored hash is no longer that one.
type PasswordChange struct {
	User         auth.UserID
	VerifiedHash string
	NewHash      string
}

// ChangePassword is `OwnPasswordChange`: the password is replaced, the flag
// stays clear, auth_version advances and every refresh token of the user is
// revoked, in one transaction.
func (Users) ChangePassword(p PasswordChange) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return auth.User{}, err
		}
		to, err := auth.DecideOwnPasswordChange(found, u, u.PasswordHash == p.VerifiedHash)
		if err != nil {
			return auth.User{}, err
		}
		if err := replacePassword(tx, replacePasswordParams{UserID: int64(p.User), Password: p.NewHash, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return auth.User{}, err
		}
		if err := revokeAll(tx, p.User); err != nil {
			return auth.User{}, err
		}
		return derivedAgain(tx, p.User, to)
	}
}

// CompleteRequiredPasswordChange is `CompletePasswordChange`: only an active,
// flagged account on the token's auth_version takes it; the password is
// replaced, the flag cleared, auth_version advanced and every refresh token
// revoked. A replayed token finds the version moved and is
// auth.ErrInvalidPasswordChangeToken.
func (Users) CompleteRequiredPasswordChange(id auth.UserID, tokenAuthVersion int64, newHash string) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		u, found, err := userByID(tx, id)
		if err != nil {
			return auth.User{}, err
		}
		to, err := auth.DecideCompletePasswordChange(found, u, tokenAuthVersion)
		if err != nil {
			return auth.User{}, err
		}
		if err := replacePassword(tx, replacePasswordParams{UserID: int64(id), Password: newHash, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return auth.User{}, err
		}
		if err := revokeAll(tx, id); err != nil {
			return auth.User{}, err
		}
		return derivedAgain(tx, id, to)
	}
}

// ResetResult is what a reset cleared.
type ResetResult struct {
	// Before is the target as it was read before the reset.
	Before auth.User
	// After is the target after: flagged, a new auth_version.
	After           auth.User
	ClearedPasskeys bool
	ClearedTOTP     bool
}

// ResetAccess is an admin's reset of another account (`ResetAccess`): the
// password becomes NewHash, the flag is set, auth_version advances, every
// passkey, the TOTP credential and every recovery code is deleted and every
// refresh token revoked, in one transaction.
func (Users) ResetAccess(actor, target auth.UserID, newHash string) db.Write[ResetResult] {
	return func(tx db.Tx) (ResetResult, error) {
		a, aFound, err := userByID(tx, actor)
		if err != nil {
			return ResetResult{}, err
		}
		t, tFound, err := userByID(tx, target)
		if err != nil {
			return ResetResult{}, err
		}
		to, err := auth.DecideResetAccess(aFound, a, tFound, t)
		if err != nil {
			return ResetResult{}, err
		}
		return resetAccess(tx, t, newHash, to)
	}
}

// BreakGlass is the operator's reset of a named active admin, or of the
// oldest active admin when username is empty (`BreakGlassReset`).
func (Users) BreakGlass(username, newHash string) db.Write[ResetResult] {
	return func(tx db.Tx) (ResetResult, error) {
		var (
			t     auth.User
			found bool
			err   error
		)
		if name := strings.TrimSpace(username); name != "" {
			t, found, err = userByUsername(tx, auth.LookupUsername(name))
		} else {
			t, found, err = oldestActiveAdmin(tx)
		}
		if err != nil {
			return ResetResult{}, err
		}
		to, err := auth.DecideBreakGlass(found, t)
		if err != nil {
			return ResetResult{}, err
		}
		return resetAccess(tx, t, newHash, to)
	}
}

// resetAccess writes ResetAccess or BreakGlassReset; to is the state the
// cell named, held against the account the write leaves.
func resetAccess(tx db.Tx, target auth.User, newHash string, to auth.AcctState) (ResetResult, error) {
	id := int64(target.ID)
	if err := resetPassword(tx, resetPasswordParams{UserID: id, Password: newHash, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return ResetResult{}, err
	}
	if err := dropFactors(tx, target.ID); err != nil {
		return ResetResult{}, err
	}
	if err := revokeAll(tx, target.ID); err != nil {
		return ResetResult{}, err
	}
	after, err := derivedAgain(tx, target.ID, to)
	if err != nil {
		return ResetResult{}, err
	}
	return ResetResult{Before: target, After: after, ClearedPasskeys: true, ClearedTOTP: true}, nil
}

// dropFactors deletes every passkey, the TOTP credential and every recovery
// code of a user (`ResetFactors`, `DropSet`).
func dropFactors(tx db.Tx, id auth.UserID) error {
	uid := int64(id)
	if err := deletePasskeys(tx, deletePasskeysParams{UserID: uid}); err != nil {
		return err
	}
	if err := deleteTOTPCredential(tx, deleteTOTPCredentialParams{UserID: uid}); err != nil {
		return err
	}
	return deleteRecoveryCodes(tx, deleteRecoveryCodesParams{UserID: uid})
}
