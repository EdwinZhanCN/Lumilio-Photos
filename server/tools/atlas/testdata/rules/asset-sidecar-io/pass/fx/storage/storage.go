package storage

// RepositoryFS is one Repository's rooted filesystem.
type RepositoryFS struct{ root string }

// WritePrivateFileAtomic writes inside the root.
func (r *RepositoryFS) WritePrivateFileAtomic(name string, data []byte) error { return nil }

// LocalPrivatePath is the host path of a private file.
func (r *RepositoryFS) LocalPrivatePath(name string) (string, error) { return r.root + "/" + name, nil }
