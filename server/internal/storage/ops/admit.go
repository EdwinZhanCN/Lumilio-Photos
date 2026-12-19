package ops

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/storage"
)

// Admit is the one function that makes a proof.Admission (INV-11): it reads the
// Repository row and the live facts of its directory itself, then asks
// storage.Admit, whose sole caller this is (DESIGN 11, amendment 303). A refused
// decision makes no proof, and a Repository the catalog does not have is
// ErrRepositoryNotFound. The generation is the cutover of the access.View that
// read the row (DESIGN 11, amendment 530). Reads are not admitted: they take no
// proof, and the old reads went on while an upload was refused.
func (s *Service) Admit(r *catalog.Reader, dl wait.Deadline, rid id.ID, expectedBytes uint64) (proof.Admission, error) {
	return Admit(s, r, dl, rid, expectedBytes)
}

// Admit is the one function that calls storage.Admit (see Service.Admit).
func Admit(s *Service, r *catalog.Reader, dl wait.Deadline, rid id.ID, expectedBytes uint64) (proof.Admission, error) {
	stamped, err := s.cfg.Catalog.StampedRepository(r, s.cfg.Coordinator.Stamper(), dl, rid)
	if err != nil {
		var none proof.Admission
		return none, err
	}
	found := stamped.Value
	if !found.Found {
		var none proof.Admission
		return none, storage.ErrRepositoryNotFound
	}
	info := hostfs.InspectPath(found.Repo.Path)
	facts := storage.WriteFactsFromCapacity(storage.DecideCapacity(storage.PathInfo{
		Writable: info.Writable, CapacityKnown: info.CapacityKnown, TotalBytes: info.TotalBytes, AvailableBytes: info.AvailableBytes,
	}, expectedBytes))
	return storage.Admit(found.Repo.Repository, facts, stamped.Cutover.Seq())
}
