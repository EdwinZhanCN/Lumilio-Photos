package hostfs

import "os"

// SyncDirectory does nothing: Windows flushes no directory. RenameNoReplace
// writes its change through instead.
func SyncDirectory(*os.File) error { return nil }
