package hostfs

import "os"

// SyncDirectory does nothing: Windows has no flush of a directory. What makes
// a move safe is that the file itself is flushed before its old name goes.
func SyncDirectory(*os.File) error { return nil }
