package compose

import (
	"strings"

	"lumilio.dev/server/internal/auth"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// HostActionNames are the names the catalog holds of what a native task is
// about, for the person who is asked to approve it: the task itself carries
// only ids and what its requester typed.
type HostActionNames struct {
	// Actor is who asked; empty when the account is gone.
	Actor string
	// Target is the Storage Location or Repository the task locates; empty for
	// a task that names none, or one that is no longer registered.
	Target string
}

// NamesOfHostAction reads the names of a.
func NamesOfHostAction(a storage.HostAction) db.Read[HostActionNames] {
	return func(q db.Query) (HostActionNames, error) {
		var out HostActionNames
		if a.ActorUserID != nil {
			u, err := authstore.Users{}.Lookup(auth.UserID(*a.ActorUserID))(q)
			if err != nil {
				return out, err
			}
			if u.Found {
				out.Actor = u.User.ShownName()
			}
		}
		switch a.Kind {
		case storage.HostActionLocateStorageLocation:
			lid, err := id.Parse(strings.TrimSpace(a.Summary.StorageLocationID))
			if err != nil {
				return out, err
			}
			l, err := store.Locations{}.ByID(lid)(q)
			if err != nil {
				return out, err
			}
			out.Target = l.Location.Name
		case storage.HostActionLocateRepository:
			rid, err := id.Parse(strings.TrimSpace(a.Summary.RepositoryID))
			if err != nil {
				return out, err
			}
			r, err := store.Repositories{}.ByID(rid)(q)
			if err != nil {
				return out, err
			}
			out.Target = r.Repo.Name
		case storage.HostActionAuthorizeStorageLocation, storage.HostActionOpenRepository:
		}
		return out, nil
	}
}
