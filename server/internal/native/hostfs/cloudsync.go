package hostfs

import "strings"

// CloudSyncProvider names the sync provider whose directory contains path, or
// "" for none. It is a warning, never a refusal. Backslashes fold to slashes
// on every platform (legacy: hostfs/cloud_sync.go).
func CloudSyncProvider(path string) string {
	known := []struct{ marker, name string }{
		{"library/mobile documents", "iCloud Drive"},
		{"/icloud drive", "iCloud Drive"},
		{"/icloudphotos", "iCloud Drive"},
		{"/iclouddrive", "iCloud Drive"},
		{"/dropbox", "Dropbox"},
		{"/google drive", "Google Drive"},
		{"/googledrive", "Google Drive"},
		{"/my drive", "Google Drive"},
		{"/onedrive", "OneDrive"},
		{"/creative cloud files", "Creative Cloud"},
	}
	lowered := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	for _, k := range known {
		if strings.Contains(lowered, k.marker) {
			return k.name
		}
	}
	return ""
}
