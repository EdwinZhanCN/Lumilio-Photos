package ops

import (
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/kernel/wait"
)

// Duplicates is the trash of a duplicate merge and its undo (INV-36; amendment
// 473): the same Delete and Restore that `POST /api/v1/assets/trash` and
// `/restore` run, with the request's own RequestID, Actor and User, one claim and
// one journal, never a step list of its own. Each refuses the whole request,
// with a *trash.Rejection, when anything blocks a move. Its one registration is
// `wire_trash.go`'s.
type Duplicates struct{ s *Service }

var _ duplicateops.Trash = Duplicates{}

// Duplicates is the service's trash as a merge asks for it. The merge
// authorized its Assets in the request's scope, which is the scope they are read
// in here.
func (s *Service) Duplicates() Duplicates { return Duplicates{s: s} }

// Delete moves the Assets of the request into their Repositories' trash.
func (d Duplicates) Delete(dl wait.Deadline, req duplicateops.TrashRequest) error {
	_, err := d.s.DeleteSelected(dl, Foreground, Of(req.Scope, req.Assets), metaOf(req))
	return err
}

// Restore moves the trashed files of the Assets of the request back.
func (d Duplicates) Restore(dl wait.Deadline, req duplicateops.TrashRequest) error {
	_, err := d.s.RestoreSelected(dl, Foreground, Of(req.Scope, req.Assets), metaOf(req))
	return err
}

func metaOf(req duplicateops.TrashRequest) Meta {
	return Meta{RequestID: req.RequestID, Actor: req.Actor, User: req.User}
}
