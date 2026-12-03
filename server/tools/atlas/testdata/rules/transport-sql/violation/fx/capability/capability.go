package capability

import "fx/repo"

// Service owns its queries.
type Service struct {
	queries *repo.Queries
	reader  *repo.Reader
}

// New wires a service.
func New(queries *repo.Queries, reader *repo.Reader) *Service {
	return &Service{queries: queries, reader: reader}
}

// User reads through the generated query set.
func (s *Service) User() string { return s.queries.GetUser() }

// Count runs hand-written SQL.
func (s *Service) Count() int { return s.reader.Query("SELECT 1") }
