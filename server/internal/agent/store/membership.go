package store

import (
	"fmt"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Membership is the old AuthorizeAssetIDs: a read of assets, which the agent's
// refs, effects and pins ask before they keep or use a set. It writes nothing.
type Membership struct{}

// authorized is the whole set or nothing: every id is an active Asset of the
// user, in the order given; a missing, deleted or foreign member refuses all of
// it with agent.ErrUnauthorized. Duplicates fail too: the old check compared the
// number of distinct owned rows with the number of ids (agent_service
// AuthorizeAssetIDs, effect_runtime.go:90).
func authorized(q db.Query, user owner.UserID, ids []id.ID) ([]id.ID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// sqlc:unsupported json_each the membership is a json_each table of the ids
	rows := q.Rows(`SELECT asset_id FROM assets
		WHERE asset_id IN (SELECT value FROM json_each(?1)) AND owner_id = ?2 AND lifecycle_state = 'active'`,
		db.IDsParam(ids), int64(user))
	defer func() { _ = rows.Close() }()
	allowed := make(map[id.ID]bool, len(ids))
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		a, err := parseID(s)
		if err != nil {
			return nil, err
		}
		allowed[a] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(allowed) != len(ids) {
		return nil, agent.ErrUnauthorized
	}
	out := make([]id.ID, len(ids))
	for i, a := range ids {
		if !allowed[a] {
			return nil, agent.ErrUnauthorized
		}
		out[i] = a
	}
	return out, nil
}

// Authorized is authorized in the scope of one user.
func (Membership) Authorized(sc owner.Scope, ids []id.ID) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		if err := agent.CheckSnapshot(ids); err != nil {
			return nil, err
		}
		out, err := authorized(q, user, ids)
		if err != nil {
			return nil, fmt.Errorf("authorize membership: %w", err)
		}
		return out, nil
	}
}
