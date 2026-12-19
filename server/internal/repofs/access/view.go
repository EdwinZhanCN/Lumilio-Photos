package access

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
)

// Stamper reads the Coordinator's cutover sequence for View and for nothing
// else: it has no exported method or field, and cannot be turned back into the
// Coordinator. The zero Stamper reads the zero Cutover (DESIGN 11, amendment
// 530).
type Stamper struct{ c *Coordinator }

// Stamper is the stamper of this Coordinator, for a unit's Config.
func (c *Coordinator) Stamper() Stamper { return Stamper{c: c} }

// read is the cutover sequence as it stands, in one cell step; 0 for the zero
// Stamper.
func (st Stamper) read() uint64 {
	if st.c == nil {
		return 0
	}
	return cell.Do(st.c.st, func(s *state) uint64 { return s.sequence() })
}

// Stamped is the value of one catalog snapshot and the cutover read before the
// snapshot began.
type Stamped[T any] struct {
	Value   T
	Cutover repofs.Cutover
}

// View reads st's sequence in one cell step, then runs read in one snapshot of
// r (catalog.View(r, dl, read)), in this order. An error is returned as
// catalog.View returns it, with the zero Stamped. It is the only function that
// makes a non-zero repofs.Cutover (rule sole-caller on repofs.MintCutover):
// a Repo cannot carry a sequence read after its row. dl is used as given; the
// caller passes dl.Within(wait.ReadSnapshot).
func View[T any](st Stamper, r *catalog.Reader, dl wait.Deadline, read db.Read[T]) (Stamped[T], error) {
	seq := st.read()
	v, err := catalog.View(r, dl, read)
	if err != nil {
		return Stamped[T]{}, err
	}
	return Stamped[T]{Value: v, Cutover: repofs.MintCutover(seq)}, nil
}
