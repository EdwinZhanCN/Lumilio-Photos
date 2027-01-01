package app

import (
	nethttp "net/http"
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/work/states"
)

// uploadQuiet is how long after its last part an upload counts as gone: a
// phone that stopped sending ends nothing by itself.
const uploadQuiet = time.Minute

// hostActivity is whether the server works, on the host interface: the host
// keeps the computer awake for it.
//
//	GET /activity   {"working": bool}
//
// Working is a delivery that runs or could run now (indexing, transcoding, a
// backup), a Repository's activity (a cloud import), or an upload under way. A
// delivery that waits for a later try is not.
func hostActivity(work func() states.LedgerFacts, running func() bool, uploadSince func(time.Time) bool, c clock.Clock) httpapi.HostRoute {
	return httpapi.HostRoute{Method: nethttp.MethodGet, Path: "/activity", Handle: func(*httpapi.Call) (any, error) {
		w := work()
		return struct {
			Working bool `json:"working"`
		}{w.Running+w.Available > 0 || running() || uploadSince(c.Now().Add(-uploadQuiet))}, nil
	}}
}
