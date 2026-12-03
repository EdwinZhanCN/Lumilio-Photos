package repo

// Queries is the generated query set.
type Queries struct{}

// New builds a query set.
func New() *Queries { return &Queries{} }

// GetUser is a generated query.
func (q *Queries) GetUser() string { return "" }

// CountUsers is a generated query.
func (q *Queries) CountUsers() int { return 0 }

// Reader is a catalog handle.
type Reader struct{}

// Query runs hand-written SQL.
func (r *Reader) Query(statement string) int { return len(statement) }

// Name is not SQL.
func (r *Reader) Name() string { return "reader" }
