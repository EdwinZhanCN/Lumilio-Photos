//go:build sqlite_fts5

package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"server/config"
	"server/internal/api/httpx"
	"server/internal/auth"
	"server/internal/catalog"
	"server/internal/event"
	"server/internal/foundation/testutil"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// newAPI registers the Event operations under humatest, signed in as the
// owner.
func newAPI(t *testing.T, deps Deps) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 1, Username: "owner", Role: "user"})))
	})
	Register(api, deps)
	return api
}

func TestListEventsProjectsToRepository(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(dir, "events.sqlite3")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(context.Background())) })
	require.NoError(t, database.Migrate(ctx))

	_, err = database.SQL.ExecContext(ctx, `
INSERT INTO users(user_id,username,password,created_at,updated_at,webauthn_user_handle)
VALUES(1,'owner','hash',1,1,x'01');
INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at)
VALUES('00000000-0000-0000-0000-000000000001','root','/events','default',1,1);
INSERT INTO repositories(repo_id,name,path,reachability,activity,created_at,updated_at,default_owner_id,storage_location_id, path_case, path_normalization)
VALUES
 ('00000000-0000-0000-0000-000000000002','first','/events/first','active','idle',1,1,1,
  '00000000-0000-0000-0000-000000000001', 'sensitive', 'none'),
 ('00000000-0000-0000-0000-000000000003','second','/events/second','active','idle',1,1,1,
  '00000000-0000-0000-0000-000000000001', 'sensitive', 'none');
INSERT INTO content_objects(content_id,hash_algorithm,full_hash,file_size,created_at)
VALUES
 ('00000000-0000-0000-0000-000000000041','blake3-v1','1111111111111111111111111111111111111111111111111111111111111111',1,1),
 ('00000000-0000-0000-0000-000000000042','blake3-v1','2222222222222222222222222222222222222222222222222222222222222222',1,1),
 ('00000000-0000-0000-0000-000000000043','blake3-v1','3333333333333333333333333333333333333333333333333333333333333333',1,1);
INSERT INTO assets(asset_id,owner_id,content_id,type,original_filename,mime_type,
 upload_time,taken_time,status,updated_at)
VALUES
 ('00000000-0000-0000-0000-000000000011',1,'00000000-0000-0000-0000-000000000041',
  'PHOTO','first.jpg','image/jpeg',1000000,1000000,'{"state":"completed"}',1),
 ('00000000-0000-0000-0000-000000000012',1,'00000000-0000-0000-0000-000000000042',
  'PHOTO','second.jpg','image/jpeg',2000000,2000000,'{"state":"completed"}',1),
 ('00000000-0000-0000-0000-000000000013',1,'00000000-0000-0000-0000-000000000043',
  'PHOTO','second-only.jpg','image/jpeg',3000000,3000000,'{"state":"completed"}',1);
INSERT INTO repository_entries(entry_id,repository_id,path,path_key,parent_key,kind,size,mtime_ns,
 stat_checked_ns,state,content_id,asset_id,revision,updated_at)
VALUES
 ('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000002','first.jpg','first.jpg','','file',1,1,1,'present','00000000-0000-0000-0000-000000000041','00000000-0000-0000-0000-000000000011',1,1),
 ('00000000-0000-0000-0000-000000000062','00000000-0000-0000-0000-000000000003','second.jpg','second.jpg','','file',1,1,1,'present','00000000-0000-0000-0000-000000000042','00000000-0000-0000-0000-000000000012',1,1),
 ('00000000-0000-0000-0000-000000000063','00000000-0000-0000-0000-000000000003','second-only.jpg','second-only.jpg','','file',1,1,1,'present','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000013',1,1);
INSERT INTO media_items(media_item_id,owner_id,repository_id,media_kind,primary_asset_id,created_at,updated_at)
VALUES
 ('00000000-0000-0000-0000-000000000021',1,'00000000-0000-0000-0000-000000000002','photo',
  '00000000-0000-0000-0000-000000000011',1,1),
 ('00000000-0000-0000-0000-000000000022',1,'00000000-0000-0000-0000-000000000003','photo',
  '00000000-0000-0000-0000-000000000012',1,1),
 ('00000000-0000-0000-0000-000000000023',1,'00000000-0000-0000-0000-000000000003','photo',
  '00000000-0000-0000-0000-000000000013',1,1);
INSERT INTO media_item_assets(asset_id,media_item_id,relation,position,created_at)
VALUES
 ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000021','original',0,1),
 ('00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000022','original',0,1),
 ('00000000-0000-0000-0000-000000000013','00000000-0000-0000-0000-000000000023','original',0,1);
INSERT INTO events(event_id,owner_id,status,start_at,end_at,generated_cover_media_item_id,
 is_hidden,algorithm_version,created_at,updated_at)
VALUES
 ('00000000-0000-0000-0000-000000000031',1,'active',2000000,2000000,
  NULL,0,'events-v1',1,1),
 ('00000000-0000-0000-0000-000000000032',1,'active',3000000,3000000,
  NULL,1,'events-v1',1,1);
INSERT INTO event_media_items(event_id,owner_id,media_item_id,position,source,evidence,created_at)
VALUES
 ('00000000-0000-0000-0000-000000000031',1,'00000000-0000-0000-0000-000000000021',0,'automatic','{}',1),
 ('00000000-0000-0000-0000-000000000031',1,'00000000-0000-0000-0000-000000000022',1,'automatic','{}',1),
 ('00000000-0000-0000-0000-000000000032',1,'00000000-0000-0000-0000-000000000023',0,'automatic','{}',1);
UPDATE events
SET generated_cover_media_item_id = CASE event_id
  WHEN '00000000-0000-0000-0000-000000000031' THEN '00000000-0000-0000-0000-000000000022'
  ELSE '00000000-0000-0000-0000-000000000023'
END;`)
	require.NoError(t, err)

	api := newAPI(t, Deps{Events: event.NewService(database.Writer, database.Reader)})
	recorder := api.Get("/api/v1/events?repository_id=00000000-0000-0000-0000-000000000002")

	require.Equal(t, http.StatusOK, recorder.Code)
	var response EventListPageDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Events, 1)
	require.Equal(t, "00000000-0000-0000-0000-000000000031", response.Events[0].EventID)
	require.Equal(t, 1, response.Events[0].MediaCount)
	require.Equal(t, 1, response.Events[0].DisplayableCount)
	require.Equal(t, "00000000-0000-0000-0000-000000000021", *response.Events[0].CoverMediaItemID)
	require.Equal(t, "00000000-0000-0000-0000-000000000011", *response.Events[0].CoverAssetID)

	allRecorder := api.Get("/api/v1/events?repository_id=00000000-0000-0000-0000-000000000003&include_hidden=true")
	require.Equal(t, http.StatusOK, allRecorder.Code)
	require.NoError(t, json.Unmarshal(allRecorder.Body.Bytes(), &response))
	require.Len(t, response.Events, 2)
	require.True(t, response.Events[0].IsHidden)

	// An old mixed Event is not present in a Repository containing only its
	// audio members; an old audio-only Event must not poison owner-wide lists.
	_, err = database.SQL.ExecContext(ctx, `
UPDATE assets SET type='AUDIO' WHERE asset_id IN (
 '00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000013');
UPDATE media_items SET media_kind='audio' WHERE media_item_id IN (
 '00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000023');`)
	require.NoError(t, err)
	for _, test := range []struct {
		name, query string
		count       int
	}{
		{"owner-wide", "?include_hidden=true", 1},
		{"visual Repository", "?repository_id=00000000-0000-0000-0000-000000000002&include_hidden=true", 1},
		{"audio Repository", "?repository_id=00000000-0000-0000-0000-000000000003&include_hidden=true", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := api.Get("/api/v1/events" + test.query)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var result EventListPageDTO
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
			require.Len(t, result.Events, test.count)
			if test.count > 0 {
				require.Equal(t, 1, result.Events[0].MediaCount)
				require.Equal(t, 1, result.Events[0].DisplayableCount)
			}
		})
	}
}

func TestListEventsRejectsInvalidRepository(t *testing.T) {
	recorder := newAPI(t, Deps{}).Get("/api/v1/events?repository_id=not-a-uuid")
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

// A projection snapshot copies each retained Event's user state (title, cover
// override, hidden) and republishes it. A rename committed while that
// projection is in flight, for example while late EXIF keeps invalidating an
// import, must fence the stale snapshot out instead of being silently reverted.
func TestPatchFencesInFlightProjection(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o700))
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(dir, "events.sqlite3")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(context.Background())) })
	require.NoError(t, database.Migrate(ctx))

	_, err = database.SQL.ExecContext(ctx, `
INSERT INTO users(user_id,username,password,created_at,updated_at,webauthn_user_handle)
VALUES(1,'owner','hash',1,1,x'01');
INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at)
VALUES('00000000-0000-0000-0000-000000000001','root','/events','default',1,1);
INSERT INTO repositories(repo_id,name,path,reachability,activity,created_at,updated_at,default_owner_id,storage_location_id, path_case, path_normalization)
VALUES('00000000-0000-0000-0000-000000000002','repo','/events/repo','active','idle',1,1,1,
       '00000000-0000-0000-0000-000000000001', 'sensitive', 'none');`)
	require.NoError(t, err)
	repositoryID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	for i, assetID := range []string{
		"00000000-0000-0000-0000-000000000011",
		"00000000-0000-0000-0000-000000000012",
	} {
		taken := int64(1_000_000 + i*1_000_000)
		_, err := testutil.InsertAssetOccurrence(ctx, database.SQL, testutil.AssetOccurrenceParams{
			AssetID: uuid.MustParse(assetID), RepositoryID: repositoryID, OwnerID: 1,
			MIMEType: "image/jpeg", FileSize: 1, UploadTime: taken, TakenTime: &taken,
		})
		require.NoError(t, err)
		mediaItemID := uuid.NewString()
		_, err = database.SQL.ExecContext(ctx, `
INSERT INTO media_items(media_item_id,owner_id,repository_id,media_kind,primary_asset_id,created_at,updated_at)
VALUES(?,1,?,'photo',?,1,1)`, mediaItemID, repositoryID.String(), assetID)
		require.NoError(t, err)
		_, err = database.SQL.ExecContext(ctx, `
INSERT INTO media_item_assets(asset_id,media_item_id,relation,position,created_at)
VALUES(?,?,'original',0,1)`, assetID, mediaItemID)
		require.NoError(t, err)
	}
	markFactsChanged := func() {
		tx, err := database.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.NoError(t, event.MarkEventFactsChangedTx(ctx, tx, 1, "asset_metadata_changed"))
		require.NoError(t, tx.Commit())
	}

	eventService := event.NewService(database.Writer, database.Reader)
	markFactsChanged()
	_, err = eventService.RebuildOwner(ctx, 1, false)
	require.NoError(t, err)
	var eventID string
	require.NoError(t, database.SQL.QueryRowContext(ctx,
		`SELECT event_id FROM events WHERE owner_id=1 AND status='active'`).Scan(&eventID))

	// Late EXIF invalidates the owner; the projection worker snapshots the
	// catalog (title still unset) before the user renames the Event.
	markFactsChanged()
	var revision uint64
	require.NoError(t, database.SQL.QueryRowContext(ctx,
		`SELECT source_revision FROM event_owner_state WHERE owner_id=1`).Scan(&revision))
	prepared, err := eventService.PrepareAtRevision(ctx, 1, revision)
	require.NoError(t, err)

	recorder := newAPI(t, Deps{Events: eventService}).Patch("/api/v1/events/"+eventID, map[string]any{"title_override": "Renamed"})
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	// The in-flight projection now tries to publish its pre-rename snapshot.
	tx, err := database.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	applyErr := eventService.ApplyPreparedRebuildTx(ctx, tx, prepared)
	if applyErr == nil {
		require.NoError(t, tx.Commit())
	} else {
		require.NoError(t, tx.Rollback())
	}

	var title sql.NullString
	require.NoError(t, database.SQL.QueryRowContext(ctx,
		`SELECT title_override FROM events WHERE event_id=?`, eventID).Scan(&title))
	require.Equal(t, "Renamed", title.String, "a stale projection reverted the user's rename")
	require.ErrorIs(t, applyErr, event.ErrStaleRevision)

	// The re-requested projection reads the rename and keeps it.
	_, err = eventService.RebuildOwner(ctx, 1, false)
	require.NoError(t, err)
	require.NoError(t, database.SQL.QueryRowContext(ctx,
		`SELECT title_override FROM events WHERE event_id=? AND status='active'`, eventID).Scan(&title))
	require.Equal(t, "Renamed", title.String)
}

// Requests the transport refuses before it reads anything: an unsupported
// Person relation or ID, and another owner's rebuild for a non-administrator.
func TestEventRequestsRefusedBeforeTheCatalog(t *testing.T) {
	api := newAPI(t, Deps{})
	for name, testCase := range map[string]struct {
		response int
		status   int
	}{
		"unsupported relation": {api.Get("/api/v1/people/1/relations?relation=appears_in").Code, http.StatusBadRequest},
		"missing relation":     {api.Get("/api/v1/people/1/relations").Code, http.StatusBadRequest},
		"zero Person ID":       {api.Get("/api/v1/people/0/events").Code, http.StatusBadRequest},
		"non-numeric Person":   {api.Get("/api/v1/people/abc/events").Code, http.StatusBadRequest},
		"another owner":        {api.Post("/api/v1/events/rebuild", map[string]any{"owner_id": 2}).Code, http.StatusForbidden},
		"another owner pause":  {api.Patch("/api/v1/events/rebuild/state", map[string]any{"paused": true, "owner_id": 2}).Code, http.StatusForbidden},
		"limit above 100":      {api.Get("/api/v1/events?limit=101").Code, http.StatusBadRequest},
		"invalid cursor":       {api.Get("/api/v1/events?cursor=bogus").Code, http.StatusBadRequest},
	} {
		require.Equal(t, testCase.status, testCase.response, name)
	}
}
