package trash

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Caller is who asks: the zero value is nobody.
type Caller struct {
	User   owner.UserID
	Signed bool
	Admin  bool
}

// Selection is the body of a confirmed lifecycle request: a list of Assets, or
// one Repository, with the confirmation.
type Selection struct {
	Assets []id.ID
	// HasRepository is the presence of `repository_id` in the body, whatever
	// it holds: the old purgeRequest tested the pointer, and parsed the value
	// only after the administrator check (legacy: api/assets/lifecycle.go:403-414,
	// types.go:204). A body that names a malformed id is still a Repository
	// request for the choice and the administrator check; the caller parses it
	// after AuthorizeSelection and sets Repository.
	HasRepository bool
	Repository    id.ID
	Confirm       bool
	// Empty is the empty-trash request, which names neither (it covers the
	// caller's scope).
	Empty bool
}

// AuthorizeSelection is the body half of INV-08, the old purgeRequest before
// its reads: the request must carry `confirm`, name exactly a selection or one
// Repository (none of either for an empty trash, which then covers the
// caller's scope), and a Repository only for an administrator. The route half
// (a session) is the gate; the handler calls this right after decoding, before
// any read. The first failure wins, in the old order.
func AuthorizeSelection(c Caller, s Selection) error {
	if !s.Confirm {
		return ErrConfirm
	}
	hasRepository := s.HasRepository || !s.Repository.IsZero()
	if (s.Empty && len(s.Assets) != 0) || (!s.Empty && len(s.Assets) == 0 && !hasRepository) || (len(s.Assets) > 0 && hasRepository) {
		return ErrChoose
	}
	if hasRepository && (!c.Signed || !c.Admin) {
		return ErrAdminRequired
	}
	return nil
}

// ErrSelectionRequired is a delete-permanently that names a Repository.
var ErrSelectionRequired = errors.New("permanent delete requires a selection")

// RequireSelection is the last check of delete-permanently, after the
// Repository of the request was found to exist: it takes a selection of
// Assets only.
func RequireSelection(s Selection) error {
	if s.HasRepository || !s.Repository.IsZero() {
		return ErrSelectionRequired
	}
	return nil
}

// Actor is the actor string of a lifecycle action: the signed-in user's
// `web:user:<id>`, `web:user` for nobody (legacy: trashRequest).
func Actor(c Caller) string {
	if c.Signed && c.User > 0 {
		return fmt.Sprintf("web:user:%d", int64(c.User))
	}
	return "web:user"
}

// ConfirmationExplicit is the confirmation type a confirmed destructive
// request records in its audit row.
const ConfirmationExplicit = "explicit_lifecycle_action"
