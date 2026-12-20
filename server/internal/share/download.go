package share

import "errors"

// The versions of an Asset a share download holds.
const (
	// VersionOriginal is the original file.
	VersionOriginal = "original"
	// VersionWeb is the web version the server produced from it: a photo's
	// large WebP, a video's web MP4, an audio's web MP3. A download of web
	// versions never holds an original in place of a missing one.
	VersionWeb = "web"
)

var (
	// ErrDownloadsDisabled is a download from a link without Allow download.
	ErrDownloadsDisabled = errors.New("downloads are not enabled for this share")
	// ErrOriginalsDisabled is a download of originals from a link without
	// Include originals.
	ErrOriginalsDisabled = errors.New("original downloads are not enabled for this share")
	// ErrUnknownVersion is a version that is neither original nor web.
	ErrUnknownVersion = errors.New("unknown download version")
)

// OriginalsAllowed is the rule of every original a share serves: the link
// allows downloads and includes originals.
func OriginalsAllowed(l Link) bool { return l.AllowDownload && l.IncludeOriginals }

// DownloadVersion decides which version a download from l holds when asked
// for asked: "" is the originals when the link includes them and the web
// versions otherwise; "original" needs Allow download and Include originals,
// "web" needs Allow download only. A link without Allow download refuses every
// download.
func DownloadVersion(l Link, asked string) (string, error) {
	if !l.AllowDownload {
		return "", ErrDownloadsDisabled
	}
	switch asked {
	case "":
		if l.IncludeOriginals {
			return VersionOriginal, nil
		}
		return VersionWeb, nil
	case VersionOriginal:
		if !l.IncludeOriginals {
			return "", ErrOriginalsDisabled
		}
		return VersionOriginal, nil
	case VersionWeb:
		return VersionWeb, nil
	}
	return "", ErrUnknownVersion
}
