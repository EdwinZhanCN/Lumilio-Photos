package storage

// FreshFacts are the three counts a fresh Default Storage Location needs
// (DESIGN 8.2 step 4, amendment 455), read in the write that deletes the
// registered default.
type FreshFacts struct {
	// Primaries is the number of Repositories with role 'primary', under any Location.
	Primaries int64
	// Children is the number of Repositories under the registered default.
	Children int64
	// Pending is the number of storage_operations rows, `running` or `failed`
	// and `rollback_required`, whose target is the registered default.
	Pending int64
}

// DecideFreshDefault is nil when a fresh default may replace the registered
// one (INV-03). Otherwise the first that holds: a Primary
// (ErrPrimaryRepositoryExists), a child Repository (ErrStorageLocationInUse),
// a pending command (ErrRepositoryBusy).
func DecideFreshDefault(f FreshFacts) error {
	switch {
	case f.Primaries > 0:
		return ErrPrimaryRepositoryExists
	case f.Children > 0:
		return ErrStorageLocationInUse
	case f.Pending > 0:
		return ErrRepositoryBusy
	}
	return nil
}
