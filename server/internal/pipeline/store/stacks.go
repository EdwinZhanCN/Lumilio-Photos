package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// RequestStackDetection records that the Repository's stack detection is owed
// (a deferred detection, DESIGN 12 and amendment 462). A second request of the
// same Repository leaves the first row as it was.
func RequestStackDetection(tx db.Tx, repository id.ID) error {
	if err := requestStackDetection(tx, requestStackDetectionParams{RepositoryID: repository.String(), RequestedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("request stack detection of %s: %w", repository, err)
	}
	return nil
}

// StackRequests lists the Repositories whose detection is owed, ordered by id.
func StackRequests(q db.Query) ([]id.ID, error) {
	rows, err := stackRequests(q)
	if err != nil {
		return nil, fmt.Errorf("read stack requests: %w", err)
	}
	var out []id.ID
	for _, row := range rows {
		r, err := parseID(row.RepositoryID)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// ClearStackRequest removes the Repository's request; an absent one is not an
// error.
func ClearStackRequest(tx db.Tx, repository id.ID) error {
	if err := clearStackRequest(tx, clearStackRequestParams{RepositoryID: repository.String()}); err != nil {
		return fmt.Errorf("clear stack request of %s: %w", repository, err)
	}
	return nil
}
