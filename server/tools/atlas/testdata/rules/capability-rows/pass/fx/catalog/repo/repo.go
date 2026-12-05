package repo

// Row is a generated row.
type Row struct{ ID string }

// Params is a generated query parameter set.
type Params struct{ ID string }

// Queries is the generated query set.
type Queries struct{}

// Get reads one row.
func (q *Queries) Get(p Params) (Row, error) { return Row{ID: p.ID}, nil }

// Querier is the generated interface.
type Querier interface {
	Get(Params) (Row, error)
}
