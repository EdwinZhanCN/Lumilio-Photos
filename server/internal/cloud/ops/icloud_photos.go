package ops

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
)

// The photo service of the iCloud web client (legacy: icloud/photo_cli.go,
// photo_database.go, photo_album.go, photo_album_photos.go, photo_asset.go,
// photo_asset_download.go): the CloudKit database the Photos web application
// reads, listed a page of records at a time.

// icloudAlbumAll is the album an import reads when its scope names none.
const icloudAlbumAll = "All Photos"

// icloudPageSize is the number of photos of one listed page (legacy:
// ICloudProvider.List).
const icloudPageSize = 200

// icloudAlbum is a built-in album: the record types its listing asks for. The
// old client exposed these and no user-made folder, and every one counts from
// the oldest, so a listing never has to start from the album's size.
type icloudAlbum struct {
	ListType string
	Filter   []icloudFilter
}

type icloudValue struct {
	Value any    `json:"value"`
	Type  string `json:"type"`
}

type icloudFilter struct {
	FieldName  string       `json:"fieldName"`
	Comparator string       `json:"comparator"`
	FieldValue *icloudValue `json:"fieldValue"`
}

func smartAlbum(listType, name string) icloudAlbum {
	return icloudAlbum{ListType: listType, Filter: []icloudFilter{{
		FieldName: "smartAlbum", Comparator: "EQUALS", FieldValue: &icloudValue{Type: "STRING", Value: name},
	}}}
}

const icloudSmartList = "CPLAssetAndMasterInSmartAlbumByAssetDate"

var icloudAlbums = map[string]icloudAlbum{
	"All Photos":       {ListType: "CPLAssetAndMasterByAddedDate"},
	"Time-lapse":       smartAlbum(icloudSmartList, "TIMELAPSE"),
	"Videos":           smartAlbum(icloudSmartList, "VIDEO"),
	"Slo-mo":           smartAlbum(icloudSmartList, "SLOMO"),
	"Bursts":           {ListType: "CPLBurstStackAssetAndMasterByAssetDate"},
	"Favorites":        smartAlbum(icloudSmartList, "FAVORITE"),
	"Panoramas":        smartAlbum(icloudSmartList, "PANORAMA"),
	"Screenshots":      smartAlbum(icloudSmartList, "SCREENSHOT"),
	"Live":             smartAlbum(icloudSmartList, "LIVE"),
	"Recently Deleted": {ListType: "CPLAssetAndMasterDeletedByExpungedDate"},
	"Hidden":           {ListType: "CPLAssetAndMasterHiddenByAssetDate"},
}

// icloudPhotos is the photo service of one session (legacy: PhotoService).
type icloudPhotos struct {
	c        *icloudClient
	endpoint string
	query    map[string]string
}

// photoService opens the photo service of the signed-in session and checks that
// the library has finished indexing (legacy: PhotoCli).
func (c *icloudClient) photoService(dl wait.Deadline) (*icloudPhotos, error) {
	root, err := c.webServiceURL("ckdatabasews")
	if err != nil {
		return nil, err
	}
	p := &icloudPhotos{
		c:        c,
		endpoint: root + "/database/1/com.apple.photos.cloud/production/private",
		query:    map[string]string{"remapEnums": "true", "getCurrentSyncToken": "true"},
	}
	text, err := c.request(dl, &icloudReq{
		method: http.MethodPost, url: p.endpoint + "/records/query", query: p.query,
		body:    `{"query":{"recordType":"CheckIndexingState"},"zoneID":{"zoneName":"PrimarySync"}}`,
		headers: c.commonHeaders(map[string]string{"Content-type": "text/plain"}),
	})
	if err != nil {
		return nil, fmt.Errorf("checkPhotoServiceState failed, err: %w", err)
	}
	var res struct {
		Records []struct {
			Fields struct {
				State struct {
					Value string `json:"value"`
				} `json:"state"`
			} `json:"fields"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		return nil, fmt.Errorf("checkPhotoServiceState unmarshal failed, err: %w, text: %s", err, text)
	}
	if len(res.Records) > 0 && res.Records[0].Fields.State.Value != "FINISHED" {
		return nil, errNotIndexed{}
	}
	return p, nil
}

// errNotIndexed is a photo library the service has not finished indexing: the
// old client's message, sentence and all, as the web client showed it.
type errNotIndexed struct{}

func (errNotIndexed) Error() string {
	return "iCloud Photo Library not finished indexing. Please try again in a few minutes."
}

// album is the album called name; "" is All Photos.
func (p *icloudPhotos) album(name string) (icloudAlbum, error) {
	if name == "" {
		name = icloudAlbumAll
	}
	a, ok := icloudAlbums[name]
	if !ok {
		return icloudAlbum{}, fmt.Errorf("album %s not found", name)
	}
	return a, nil
}

// The fields of the records a listing asks for (legacy: listQueryGenerate).
var icloudDesiredKeys = []string{
	"resJPEGFullWidth", "resJPEGFullHeight", "resJPEGFullFileType", "resJPEGFullFingerprint", "resJPEGFullRes",
	"resJPEGLargeWidth", "resJPEGLargeHeight", "resJPEGLargeFileType", "resJPEGLargeFingerprint", "resJPEGLargeRes",
	"resJPEGMedWidth", "resJPEGMedHeight", "resJPEGMedFileType", "resJPEGMedFingerprint", "resJPEGMedRes",
	"resJPEGThumbWidth", "resJPEGThumbHeight", "resJPEGThumbFileType", "resJPEGThumbFingerprint", "resJPEGThumbRes",
	"resVidFullWidth", "resVidFullHeight", "resVidFullFileType", "resVidFullFingerprint", "resVidFullRes",
	"resVidMedWidth", "resVidMedHeight", "resVidMedFileType", "resVidMedFingerprint", "resVidMedRes",
	"resVidSmallWidth", "resVidSmallHeight", "resVidSmallFileType", "resVidSmallFingerprint", "resVidSmallRes",
	"resSidecarWidth", "resSidecarHeight", "resSidecarFileType", "resSidecarFingerprint", "resSidecarRes",
	"itemType", "dataClassType", "filenameEnc", "originalOrientation",
	"resOriginalWidth", "resOriginalHeight", "resOriginalFileType", "resOriginalFingerprint", "resOriginalRes",
	"resOriginalAltWidth", "resOriginalAltHeight", "resOriginalAltFileType", "resOriginalAltFingerprint", "resOriginalAltRes",
	"resOriginalVidComplWidth", "resOriginalVidComplHeight", "resOriginalVidComplFileType",
	"resOriginalVidComplFingerprint", "resOriginalVidComplRes",
	"isDeleted", "isExpunged", "dateExpunged", "remappedRef", "recordName", "recordType", "recordChangeTag", "masterRef",
	"adjustmentRenderType", "assetDate", "addedDate", "isFavorite", "isHidden", "orientation", "duration",
	"assetSubtype", "assetSubtypeV2", "assetHDRType", "burstFlags", "burstFlagsExt", "burstId", "captionEnc",
	"locationEnc", "locationV2Enc", "locationLatitude", "locationLongitude", "adjustmentType", "timeZoneOffset",
	"vidComplDurValue", "vidComplDurScale", "vidComplDispValue", "vidComplDispScale", "vidComplVisibilityState",
	"customRenderedValue", "containerId", "itemId", "position", "isKeyAsset",
}

// icloudRecord is a CloudKit record of a listing.
type icloudRecord struct {
	RecordName string `json:"recordName"`
	RecordType string `json:"recordType"`
	Fields     struct {
		FilenameEnc            struct{ Value string } `json:"filenameEnc"`
		ResOriginalRes         icloudResource         `json:"resOriginalRes"`
		ResOriginalFingerprint struct{ Value string } `json:"resOriginalFingerprint"`
		ResOriginalFileType    struct{ Value string } `json:"resOriginalFileType"`

		ResOriginalVidComplRes         icloudResource         `json:"resOriginalVidComplRes"`
		ResOriginalVidComplFingerprint struct{ Value string } `json:"resOriginalVidComplFingerprint"`
		ResOriginalVidComplFileType    struct{ Value string } `json:"resOriginalVidComplFileType"`
	} `json:"fields"`
	Created struct {
		Timestamp int64 `json:"timestamp"`
	} `json:"created"`
	Deleted bool `json:"deleted"`
}

type icloudResource struct {
	Value struct {
		Size        int    `json:"size"`
		DownloadURL string `json:"downloadURL"`
	} `json:"value"`
}

// icloudPhoto is a photo, from its master record (legacy: PhotoAsset).
type icloudPhoto struct{ master *icloudRecord }

func (a icloudPhoto) id() string { return a.master.RecordName }

// filename is the name the account gave the photo, decoded and cleaned of the
// characters a path does not keep, or its id.
func (a icloudPhoto) filename(live bool) string {
	name := cleanICloudFilename(a.master.RecordName)
	if v := a.master.Fields.FilenameEnc.Value; v != "" {
		if bs, _ := base64.StdEncoding.DecodeString(v); len(bs) > 0 {
			name = cleanICloudFilename(string(bs))
		}
	}
	if !live {
		return name
	}
	if parts := strings.SplitN(name, ".", 2); len(parts) == 2 {
		return parts[0] + ".MOV"
	}
	return name + ".MOV"
}

func (a icloudPhoto) added() time.Time { return time.UnixMilli(a.master.Created.Timestamp) }

// isLive is a photo with a video component.
func (a icloudPhoto) isLive() bool {
	f := a.master.Fields
	return f.ResOriginalVidComplRes.Value.DownloadURL != "" && f.ResOriginalRes.Value.DownloadURL != ""
}

// original is the resource of the original file, or of the video component of a
// live photo.
func (a icloudPhoto) original(live bool) icloudResource {
	if live {
		return a.master.Fields.ResOriginalVidComplRes
	}
	return a.master.Fields.ResOriginalRes
}

var icloudInvalidChars = map[rune]bool{}

func init() {
	for _, r := range ` !@#$%^&()+=[]{};:'",.<>/?\|` {
		icloudInvalidChars[r] = true
	}
}

func cleanICloudName(s string) string {
	l := []rune(s)
	for i, v := range l {
		if icloudInvalidChars[v] {
			l[i] = '_'
		}
	}
	return string(l)
}

func cleanICloudFilename(s string) string {
	ext := filepath.Ext(s)
	return cleanICloudName(s[:len(s)-len(ext)]) + ext
}

// photosAt lists the photos of an album from a rank (legacy:
// GetPhotosByOffset): the masters of the records answered.
func (p *icloudPhotos) photosAt(dl wait.Deadline, a icloudAlbum, offset, limit int64) ([]icloudPhoto, error) {
	filter := append([]icloudFilter{
		{FieldName: "startRank", FieldValue: &icloudValue{Type: "INT64", Value: offset}, Comparator: "EQUALS"},
		{FieldName: "direction", FieldValue: &icloudValue{Type: "STRING", Value: "ASCENDING"}, Comparator: "EQUALS"},
	}, a.Filter...)
	text, err := p.c.request(dl, &icloudReq{
		method: http.MethodPost, url: p.endpoint + "/records/query", query: p.query, headers: p.c.commonHeaders(nil),
		body: map[string]any{
			"query":        map[string]any{"filterBy": filter, "recordType": a.ListType},
			"resultsLimit": limit,
			"desiredKeys":  icloudDesiredKeys,
			"zoneID":       map[string]any{"zoneName": "PrimarySync"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("get album photos failed, err: %w", err)
	}
	var res struct {
		Records []*icloudRecord `json:"records"`
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		return nil, fmt.Errorf("get album photos unmarshal failed, err: %w", err)
	}
	var out []icloudPhoto
	for _, r := range res.Records {
		if r.RecordType == "CPLMaster" {
			out = append(out, icloudPhoto{master: r})
		}
	}
	return out, nil
}

// find walks the album from its first photo for the one with an id (legacy:
// WalkPhotos); a failed page ends the walk as not found.
func (p *icloudPhotos) find(dl wait.Deadline, a icloudAlbum, photo string) (icloudPhoto, bool) {
	for offset := int64(0); ; {
		page, err := p.photosAt(dl, a, offset, icloudPageSize)
		if err != nil || len(page) == 0 {
			return icloudPhoto{}, false
		}
		for _, ph := range page {
			if ph.id() == photo {
				return ph, true
			}
		}
		offset += int64(len(page))
	}
}

// download streams a photo's original, or its live video, and answers the
// reader (legacy: PhotoAsset.Download). The bound is ten minutes, or the time
// 100 KB/s would take when that is longer.
func (p *icloudPhotos) download(dl wait.Deadline, ph icloudPhoto, live bool) (io.ReadCloser, error) {
	res := ph.original(live)
	timeout := 10 * time.Minute
	if res.Value.Size > 0 {
		if slow := time.Duration(res.Value.Size/1024/100) * time.Second; slow > timeout {
			timeout = slow
		}
	}
	body, err := p.c.requestStream(dl, &icloudReq{
		method: http.MethodGet, url: res.Value.DownloadURL, headers: p.c.commonHeaders(nil),
		expect: []int{http.StatusOK}, timeout: timeout,
	})
	if err != nil {
		return body, fmt.Errorf("download %s(timeout: %s) failed: %w", ph.filename(live), timeout, err)
	}
	return body, nil
}
