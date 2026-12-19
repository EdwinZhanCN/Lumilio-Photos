package ops

import (
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// admit is the role-aware policy of an action on the facts of a Repository row
// read under the command's lease (legacy: admitRepositoryAction). A journal that
// targets the Repository and is not the command's own makes the action wait
// (pending_operation) or, when recovery cannot decide it, withholds it
// (DESIGN 8.2 step 4). own is the command's own journal row, which does not
// count against itself.
func (s *Service) admit(dl wait.Deadline, r store.Repo, own string, a policy.Action, inaccessible bool) error {
	pending, err := s.pendingOnRepository(dl, r, own)
	if err != nil {
		return err
	}
	v := policy.DeriveActions(policy.Facts{
		Role: r.Role, Reachability: r.Reachability, Activity: r.Activity,
		PendingOperation: pending, OriginalInaccessible: inaccessible,
	}).Verdict(a)
	if v.Allowed() {
		return nil
	}
	return &policy.Unavailable{Subject: "repository", Action: a, Blockers: v.Blockers, Alternatives: v.Alternatives}
}

func (s *Service) pendingOnRepository(dl wait.Deadline, r store.Repo, own string) (bool, error) {
	rows, err := s.cfg.Catalog.IncompleteOperations(nil, dl)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.OperationID != own && row.TargetType == "repository" && row.TargetID == r.ID.String() {
			return true, nil
		}
	}
	return false, nil
}
