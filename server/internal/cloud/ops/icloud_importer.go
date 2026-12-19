package ops

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

// icloudLiveSuffix is what a live photo's key carries for its video component.
const icloudLiveSuffix = ":live"

// icloudImporter is a stored session used for an import (legacy:
// ICloudProvider): it is opened and signed in on first use, and the photos it
// listed are kept, so a download finds them without walking the album. One
// goroutine uses it at a time.
type icloudImporter struct {
	dir    string
	ep     ICloudEndpoints
	clock  clock.Clock
	client *icloudClient
	photos *icloudPhotos
	seen   map[string]icloudPhoto
}

var _ Importer = (*icloudImporter)(nil)

// open makes the client of the session directory and checks the stored session
// (legacy: ensureClient). The importer holds no password, so a session Apple no
// longer accepts is an error here and the credential asks for the password
// again; the old sign-in at this point could not succeed either.
func (m *icloudImporter) open(dl wait.Deadline) error {
	if m.client != nil {
		return nil
	}
	client, err := newICloudClient(m.dir, "", "", m.ep, m.clock)
	if err != nil {
		return fmt.Errorf("create icloud client: %w", err)
	}
	if client.session.SessionToken == "" {
		return errors.New("icloud authenticate: login failed: no stored session")
	}
	if err := client.validateToken(dl); err != nil {
		return fmt.Errorf("icloud authenticate: login failed: %w", err)
	}
	_ = client.flush()
	m.client = client
	return nil
}

// ForceAuth checks the stored session.
func (m *icloudImporter) ForceAuth(dl wait.Deadline) error { return m.open(dl) }

func (m *icloudImporter) service(dl wait.Deadline) (*icloudPhotos, error) {
	if err := m.open(dl); err != nil {
		return nil, err
	}
	if m.photos == nil {
		p, err := m.client.photoService(dl)
		if err != nil {
			return nil, fmt.Errorf("icloud photo service: %w", err)
		}
		m.photos = p
	}
	return m.photos, nil
}

// List is one page of the photos of the album the scope names (All Photos for
// none), from the offset the cursor holds; a live photo is two files.
func (m *icloudImporter) List(dl wait.Deadline, cursor string, scope map[string]string) (Page, error) {
	photos, err := m.service(dl)
	if err != nil {
		return Page{}, err
	}
	name := icloudAlbumAll
	if requested := strings.TrimSpace(scope["album"]); requested != "" {
		name = requested
	}
	album, err := photos.album(name)
	if err != nil {
		return Page{}, fmt.Errorf("get remote album %q: %w", name, err)
	}
	var offset int64
	if cursor != "" {
		if parsed, err := strconv.ParseInt(cursor, 10, 64); err == nil {
			offset = parsed
		}
	}
	got, err := photos.photosAt(dl, album, offset, icloudPageSize)
	if err != nil {
		return Page{}, fmt.Errorf("get photos by offset %d: %w", offset, err)
	}
	if m.seen == nil {
		m.seen = map[string]icloudPhoto{}
	}
	var files []RemoteFile
	for _, ph := range got {
		m.seen[ph.id()] = ph
		f := ph.master.Fields
		files = append(files, RemoteFile{
			Key: ph.id(), Filename: ph.filename(false), Size: int64(f.ResOriginalRes.Value.Size),
			MIME: f.ResOriginalFileType.Value, ETag: f.ResOriginalFingerprint.Value, ModifiedAt: ph.added(), Deleted: ph.master.Deleted,
		})
		if ph.isLive() {
			files = append(files, RemoteFile{
				Key: ph.id() + icloudLiveSuffix, Filename: ph.filename(true), Size: int64(f.ResOriginalVidComplRes.Value.Size),
				MIME: f.ResOriginalVidComplFileType.Value, ETag: f.ResOriginalVidComplFingerprint.Value, ModifiedAt: ph.added(), Deleted: ph.master.Deleted,
			})
		}
	}
	page := Page{Files: files}
	if page.HasMore = len(got) == icloudPageSize; page.HasMore {
		page.Cursor = strconv.FormatInt(offset+int64(len(got)), 10)
	}
	return page, nil
}

// Download streams the original of a listed photo, or the video of a live one
// (a key that ends with ":live"), to dst. A photo this importer did not list is
// looked for by walking All Photos.
func (m *icloudImporter) Download(dl wait.Deadline, key string, dst io.Writer) (int64, error) {
	live := strings.HasSuffix(key, icloudLiveSuffix)
	assetID := strings.TrimSuffix(key, icloudLiveSuffix)
	photos, err := m.service(dl)
	if err != nil {
		return 0, err
	}
	target, ok := m.seen[assetID]
	if !ok {
		album, err := photos.album(icloudAlbumAll)
		if err != nil {
			return 0, fmt.Errorf("get all photos album: %w", err)
		}
		if target, ok = photos.find(dl, album, assetID); !ok {
			return 0, fmt.Errorf("photo %s not found in iCloud", assetID)
		}
	}
	reader, err := photos.download(dl, target, live)
	if err != nil {
		return 0, fmt.Errorf("download photo %s: %w", key, err)
	}
	defer func() { _ = reader.Close() }()
	written, err := io.Copy(dst, reader)
	if err != nil {
		return written, fmt.Errorf("write photo %s: %w", key, err)
	}
	return written, nil
}
