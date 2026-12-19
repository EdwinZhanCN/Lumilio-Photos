package store

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/setup"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// CreatePrimary is the setup write `create-primary` (INV-01, INV-03): one
// transaction that steps bootstrap-phase PrimaryCreated from the stored row
// before the insert (its refusals, ErrPrimaryRepositoryExists then
// ErrAdminRequired, decided by the cell from the gates read here; amendment
// 506), inserts the Primary row through storage/store (whose repository-role
// table refuses a second one) and writes `ready` (QUESTIONS E63).
func (SystemState) CreatePrimary(p storagestore.NewRepository) db.Write[storagestore.Repo] {
	return primaryCreated(storagestore.Repositories{}.CreatePrimary(p))
}

// AdoptPrimary is the setup write `adopt-primary`: the same step, the insert
// of the leftover Repository as the Primary, and the write of `ready`.
func (SystemState) AdoptPrimary(p storagestore.NewRepository) db.Write[storagestore.Repo] {
	return primaryCreated(storagestore.Repositories{}.AdoptPrimary(p))
}

func primaryCreated(insert db.Write[storagestore.Repo]) db.Write[storagestore.Repo] {
	return func(tx db.Tx) (storagestore.Repo, error) {
		st, err := stateRow(tx)
		if err != nil {
			return storagestore.Repo{}, err
		}
		g, err := gates(tx)
		if err != nil {
			return storagestore.Repo{}, err
		}
		to, err := setup.DecidePrimaryCreated(st.Phase, g)
		if err != nil {
			return storagestore.Repo{}, err
		}
		repo, err := insert(tx)
		if err != nil {
			return storagestore.Repo{}, err
		}
		return repo, writePhase(tx, st, to)
	}
}
