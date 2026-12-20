package share

import (
	"errors"
	"testing"
)

// Every cell of the two switches and the version asked for.
func TestDownloadVersion(t *testing.T) {
	for _, c := range []struct {
		allow, originals bool
		asked, want      string
		err              error
	}{
		{false, false, "", "", ErrDownloadsDisabled},
		{false, false, VersionWeb, "", ErrDownloadsDisabled},
		{false, true, VersionOriginal, "", ErrDownloadsDisabled},
		{true, false, "", VersionWeb, nil},
		{true, false, VersionWeb, VersionWeb, nil},
		{true, false, VersionOriginal, "", ErrOriginalsDisabled},
		{true, true, "", VersionOriginal, nil},
		{true, true, VersionOriginal, VersionOriginal, nil},
		{true, true, VersionWeb, VersionWeb, nil},
		{true, true, "thumbnail", "", ErrUnknownVersion},
	} {
		got, err := DownloadVersion(Link{AllowDownload: c.allow, IncludeOriginals: c.originals}, c.asked)
		if got != c.want || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("allow=%v originals=%v asked %q: %q %v, want %q %v", c.allow, c.originals, c.asked, got, err, c.want, c.err)
		}
	}
	if OriginalsAllowed(Link{AllowDownload: true}) || OriginalsAllowed(Link{IncludeOriginals: true}) || !OriginalsAllowed(Link{AllowDownload: true, IncludeOriginals: true}) {
		t.Error("originals need both switches")
	}
}
