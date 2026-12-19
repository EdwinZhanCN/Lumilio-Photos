package ops

import (
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/scan/compose"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// DeriveBatch is how many Repositories one pass of the deriver asks for.
const DeriveBatch = 256

func source() work.Source {
	return work.Source{Name: "repository-scans", Read: func(now time.Time) db.Read[states.Plan] { return compose.Derive(now, DeriveBatch) }}
}
