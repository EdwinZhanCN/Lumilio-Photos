// Package ops is the people unit's commands and reads (legacy:
// server/internal/people, the parts the API calls): the corrections of a
// person and of its faces, the synchronous people rebuild and its fence, and
// the reads of people, their faces and their crops. Every change is a write of
// people/store, which steps its cell; this package composes them and decides
// the rebuild's recognition (DESIGN 5.3, 6.6).
package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Clock   clock.Clock
	// IDs names each rebuild: its fence names it by this id alone (DESIGN
	// 6.6, amendment 564).
	IDs id.Source
	// Runs is the rebuild's state; nil for a new idle one.
	Runs *Rebuilds
}

// Service is the unit's commands.
type Service struct {
	cfg  Config
	runs *Rebuilds
}

// New returns the service.
func New(cfg Config) *Service {
	runs := cfg.Runs
	if runs == nil {
		runs = NewRebuilds()
	}
	return &Service{cfg: cfg, runs: runs}
}

// Rebuilds is the rebuild state, read by an apply of face results for the
// rebuilds it saw ended.
func (s *Service) Rebuilds() *Rebuilds { return s.runs }

// Ended is Rebuilds.Ended of the service's rebuild: the rebuilds a face
// apply may find stale. *Service is the pipeline's RebuildEnds, registered by
// the wiring (DESIGN 8.2, amendment 564).
func (s *Service) Ended() []people.Fence { return s.runs.Ended() }

// Settle is startup step 6 for the unit (DESIGN 8.2): a fence a dead process
// left is removed, whatever it names. The rebuild itself was in memory and is
// idle in the new process (`* x restart`).
func (s *Service) Settle(dl wait.Deadline) error {
	if err := s.cfg.Catalog.ClearAllFences(dl); err != nil {
		return fmt.Errorf("clear the people rebuild fence a dead process left: %w", err)
	}
	return nil
}

// Rename is PATCH /api/v1/people/{id} (legacy: people.go:270-295): the person
// takes the trimmed name and is confirmed (people/store refuses a person the
// scope does not see, 404, and a blank name), then the person as it now is.
func (s *Service) Rename(req Request, sc owner.Scope, cluster people.ClusterID, name string) (people.Person, error) {
	if err := s.cfg.Catalog.Rename(req.Deadline(wait.WriteForeground), sc, cluster, name); err != nil {
		return people.Person{}, err
	}
	return s.cfg.Catalog.Get(req.Deadline(wait.ReadSnapshot), sc, cluster, id.ID{})
}

// SetHidden is PUT /api/v1/people/{id}/hidden (legacy: people.go:396-418):
// the flag is written, then the person is read. A person with no face on an
// active Asset is written and then not found (the sweep's "not a cell
// matter").
func (s *Service) SetHidden(req Request, sc owner.Scope, cluster people.ClusterID, hidden bool) (people.Person, error) {
	if err := s.cfg.Catalog.SetHidden(req.Deadline(wait.WriteForeground), sc, cluster, hidden); err != nil {
		return people.Person{}, err
	}
	return s.cfg.Catalog.Get(req.Deadline(wait.ReadSnapshot), sc, cluster, id.ID{})
}

// SetCover is PUT /api/v1/people/{id}/cover: the face becomes the cover; the
// answer is the person as corrected.
func (s *Service) SetCover(req Request, sc owner.Scope, cluster people.ClusterID, face people.FaceID) (*people.Person, error) {
	if err := s.cfg.Catalog.SetCover(req.Deadline(wait.WriteForeground), sc, cluster, face); err != nil {
		return nil, err
	}
	return s.corrected(req, sc, cluster)
}

// Merge is POST /api/v1/people/{id}/merge: the sources' members join the
// target, the sources go; the answer is the target as corrected.
func (s *Service) Merge(req Request, sc owner.Scope, target people.ClusterID, sources []people.ClusterID) (*people.Person, error) {
	if err := s.cfg.Catalog.Merge(req.Deadline(wait.WriteForeground), sc, target, sources); err != nil {
		return nil, err
	}
	return s.corrected(req, sc, target)
}

// Move is POST /api/v1/people/{id}/faces/{faceId}/move: the face becomes a
// manual member of target. The face is not checked to belong to the path's
// person (the sweep's "not a cell matter"); the answer is the path's person as
// corrected.
func (s *Service) Move(req Request, sc owner.Scope, path people.ClusterID, face people.FaceID, target people.ClusterID) (*people.Person, error) {
	if err := s.cfg.Catalog.Move(req.Deadline(wait.WriteForeground), sc, face, target); err != nil {
		return nil, err
	}
	return s.corrected(req, sc, path)
}

// Remove is POST /api/v1/people/{id}/faces/{faceId}/remove: the face leaves
// the person; the answer is the person as corrected.
func (s *Service) Remove(req Request, sc owner.Scope, cluster people.ClusterID, face people.FaceID) (*people.Person, error) {
	if err := s.cfg.Catalog.Remove(req.Deadline(wait.WriteForeground), sc, cluster, face); err != nil {
		return nil, err
	}
	return s.corrected(req, sc, cluster)
}

// corrected reloads the path's person after a correction (legacy:
// people.go:613-623): a person the correction emptied and removed is nil, the
// web client's signal to navigate away.
func (s *Service) corrected(req Request, sc owner.Scope, cluster people.ClusterID) (*people.Person, error) {
	p, err := s.cfg.Catalog.Get(req.Deadline(wait.ReadSnapshot), sc, cluster, id.ID{})
	if errors.Is(err, people.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
