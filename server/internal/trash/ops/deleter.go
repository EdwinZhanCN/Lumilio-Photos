package ops

import (
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/kernel/wait"
)

// Deleter is the Delete of a duplicate merge (INV-36; amendment 473): the same
// Delete that `POST /api/v1/assets/trash` runs (legacy:
// assetService.DeleteAssets, `server/internal/assets/service.go:661-666`), with
// the request's own RequestID, Actor and User, one claim and one journal, never a
// step list of its own. It refuses the whole request, with a *trash.Rejection,
// when anything blocks a move. Its one registration is `wire_trash.go`'s.
type Deleter struct{ s *Service }

var _ duplicateops.Deleter = Deleter{}

// Deleter is the service's Delete as a merge asks for it. The merge's Prepare
// authorized its Assets in the request's scope, which is the scope they are read
// in here.
func (s *Service) Deleter() Deleter { return Deleter{s: s} }

// Delete moves the Assets of the request into their Repositories' trash.
func (d Deleter) Delete(dl wait.Deadline, req duplicateops.DeleteRequest) error {
	_, err := d.s.DeleteSelected(dl, Foreground, Of(req.Scope, req.Assets), Meta{
		RequestID: req.RequestID, Actor: req.Actor, User: req.User,
	})
	return err
}
