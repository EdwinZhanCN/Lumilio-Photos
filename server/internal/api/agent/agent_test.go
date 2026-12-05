package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"server/config"
	"server/internal/agent/core"
	"server/internal/agent/pins"
	"server/internal/agent/ref"
	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type streamTestAgentService struct {
	resumeRun *core.AgentRun
	resumeErr error
	cancelled chan uuid.UUID
}

func (streamTestAgentService) EnsureThread(context.Context, int32, string, string, core.ThreadBindings) error {
	return nil
}
func (streamTestAgentService) AskAgent(context.Context, int32, string, string, string, ...chan<- *core.SideChannelEvent) (*core.AgentRun, error) {
	return nil, nil
}
func (s streamTestAgentService) ResumeAgent(context.Context, int32, string, *adk.ResumeParams, ...chan<- *core.SideChannelEvent) (*core.AgentRun, error) {
	return s.resumeRun, s.resumeErr
}
func (s streamTestAgentService) CancelRun(_ context.Context, _ int32, _ string, runID uuid.UUID) (string, error) {
	if s.cancelled != nil {
		s.cancelled <- runID
	}
	return "cancelled", nil
}
func (streamTestAgentService) FinishRun(_ context.Context, _ int32, _ string, _ uuid.UUID, status string) (string, error) {
	return status, nil
}
func (streamTestAgentService) GetEffectReceipt(context.Context, int32, string, uuid.UUID) (core.EffectReceipt, string, error) {
	return core.EffectReceipt{}, "", nil
}
func (streamTestAgentService) GetAvailableTools() []*schema.ToolInfo { return nil }
func (streamTestAgentService) GetToolsByMode(string) []*schema.ToolInfo {
	return nil
}

// newAPI registers the Agent operations under humatest, signed in as userID.
func newAPI(t *testing.T, deps Deps, userID int) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: userID, Username: "tester", Role: "user"})))
	})
	Register(api, deps)
	return api
}

func TestChatRequiresKnownExplicitMode(t *testing.T) {
	api := newAPI(t, Deps{}, 1)
	for name, body := range map[string]map[string]any{
		"missing": {"query": "hello"},
		"unknown": {"query": "hello", "mode": "untrusted"},
	} {
		t.Run(name, func(t *testing.T) {
			response := api.Post("/api/v1/agent/chat", body)
			require.Equal(t, http.StatusBadRequest, response.Code)
			require.Equal(t, problem.MediaType, response.Header().Get("Content-Type"))
		})
	}
}

func TestResumeChatClassifiesOnlyMissingOrStaleIdentityAsNotFound(t *testing.T) {
	for name, testCase := range map[string]struct {
		err    error
		status int
	}{
		"missing":  {err: sql.ErrNoRows, status: http.StatusNotFound},
		"internal": {err: errors.New("checkpoint backend failed"), status: http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			api := newAPI(t, Deps{Agent: streamTestAgentService{resumeErr: testCase.err}}, 1)
			response := api.Post("/api/v1/agent/chat/resume", map[string]any{"thread_id": "thread-1", "targets": map[string]any{}})
			require.Equal(t, testCase.status, response.Code)
			require.Equal(t, problem.MediaType, response.Header().Get("Content-Type"))
		})
	}
}

func TestFormatAgentEventNeverEmitsProviderReasoning(t *testing.T) {
	event := &adk.AgentEvent{
		AgentName: "agent",
		Output: &adk.AgentOutput{MessageOutput: &adk.MessageVariant{Message: &schema.Message{
			Role: schema.Assistant, Content: "answer", ReasoningContent: "private chain",
		}}},
	}
	data := formatAgentEvent(event)
	require.Equal(t, "answer", data["output"])
	require.NotContains(t, data, "reasoning")
	require.NotContains(t, data, "reasoning_content")
}

// A resumed run streams its identity, then the agent and side-channel
// events, then its terminal status and done, each as one SSE frame that
// nginx must not buffer.
func TestResumeStreamsRunEventsInOrder(t *testing.T) {
	iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	runID := uuid.New()
	run := &core.AgentRun{RunID: runID, ThreadID: "thread-1", Iterator: iter}
	gen.Send(&adk.AgentEvent{
		AgentName: "TestAgent",
		Output: &adk.AgentOutput{MessageOutput: &adk.MessageVariant{Message: &schema.Message{
			Role: schema.Assistant, Content: "Hello from agent!",
		}}},
	})
	gen.Close()

	// The stream is the operation's response, so drive it through the
	// resume operation.
	api := newAPI(t, Deps{Agent: sideChannelAgent{streamTestAgentService{resumeRun: run}, []*core.SideChannelEvent{
		{Type: "tool_execution", Timestamp: 12345, Tool: core.ToolIdentity{Name: "test_tool"}},
	}}}, 1)
	response := api.Post("/api/v1/agent/chat/resume", map[string]any{"thread_id": "thread-1", "targets": map[string]any{}})

	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "text/event-stream", response.Header().Get("Content-Type"))
	require.Equal(t, "no-cache", response.Header().Get("Cache-Control"))
	require.Equal(t, "no", response.Header().Get("X-Accel-Buffering"))
	body := response.Body.String()
	require.True(t, strings.HasPrefix(body,
		`event: session_info`+"\n"+`data: {"run_id":"`+runID.String()+`","thread_id":"thread-1"}`+"\n\n"+
			`event: run_status`+"\n"+`data: {"run_id":"`+runID.String()+`","status":"running"}`+"\n\n"), body)
	require.Contains(t, body, "event: side_event\ndata: ")
	require.Contains(t, body, "test_tool")
	require.Contains(t, body, "event: message\ndata: {\"agent_name\":\"TestAgent\",\"output\":\"Hello from agent!\"}\n\n")
	require.True(t, strings.HasSuffix(body,
		`event: run_status`+"\n"+`data: {"run_id":"`+runID.String()+`","status":"completed"}`+"\n\n"+
			"event: done\ndata: {}\n\n"), body)
}

// sideChannelAgent publishes its side events on the operation's side
// channel before it hands back the resumed run.
type sideChannelAgent struct {
	streamTestAgentService
	side []*core.SideChannelEvent
}

func (s sideChannelAgent) ResumeAgent(_ context.Context, _ int32, _ string, _ *adk.ResumeParams, channels ...chan<- *core.SideChannelEvent) (*core.AgentRun, error) {
	for _, event := range s.side {
		channels[0] <- event
	}
	return s.resumeRun, nil
}

// A client that goes away cancels its run, and the stream returns at once.
func TestStreamCancelsTheRunWhenTheClientGoesAway(t *testing.T) {
	iter, _ := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	runID := uuid.New()
	cancelled := make(chan uuid.UUID, 1)
	service := streamTestAgentService{cancelled: cancelled}

	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agent/chat", nil).WithContext(ctx)
	recorder := httptest.NewRecorder()
	cancel()

	done := make(chan struct{})
	go func() {
		streamAgentEvents(request, sender{r: request, send: func(string, any) bool { return true }}, service,
			&core.AgentRun{RunID: runID, ThreadID: "thread-1", Iterator: iter}, make(chan *core.SideChannelEvent), 1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream did not return after the client went away")
	}
	require.Equal(t, runID, <-cancelled)
	require.Empty(t, recorder.Body.String())
}

// The sender writes nothing once the client has gone, "{}" for nil data,
// and the marshal-failure error event for data that is not JSON.
func TestSenderFraming(t *testing.T) {
	type frame struct {
		event string
		data  string
	}
	var frames []frame
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	// send receives the pre-encoded json.RawMessage.
	s := sender{r: request, send: func(event string, value any) bool {
		frames = append(frames, frame{event, string(value.(json.RawMessage))})
		return true
	}}
	s.event("done", nil)
	s.event("bad", map[string]any{"value": make(chan int)})
	require.Equal(t, []frame{{"done", "{}"}, {"error", `{"error":"failed to marshal data"}`}}, frames)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	frames = nil
	s.r = request.WithContext(ctx)
	s.event("done", nil)
	require.Empty(t, frames)
}

// INV-4: missing, cross-thread and cross-user refs are indistinguishable;
// all answer 404 without leaking existence.
func TestRefScopeIsolation(t *testing.T) {
	store := ref.NewMemoryStore(0, 0)
	owner := ref.Scope{UserID: 1, ThreadID: "thread-a"}
	r, createErr := store.Create(context.Background(), owner, ref.Plan{Op: "filter_assets"}, "test", "", []uuid.UUID{uuid.New()}, false)
	require.Nil(t, createErr)

	cases := map[string]struct {
		userID int
		path   string
	}{
		"cross user":     {2, "/api/v1/agent/refs/" + r.ID + "?thread_id=thread-a"},
		"cross thread":   {1, "/api/v1/agent/refs/" + r.ID + "?thread_id=thread-b"},
		"missing ref":    {1, "/api/v1/agent/refs/r99?thread_id=thread-a"},
		"missing thread": {1, "/api/v1/agent/refs/" + r.ID},
	}
	for name, testCase := range cases {
		api := newAPI(t, Deps{Refs: store}, testCase.userID)
		for _, suffix := range []string{"", "/assets", "/music"} {
			path, query, _ := strings.Cut(testCase.path, "?")
			target := path + suffix
			if query != "" {
				target += "?" + query
			}
			response := api.Get(target)
			require.Equal(t, http.StatusNotFound, response.Code, "%s%s: must be 404", name, suffix)
		}
	}

}

func TestResolveRefHappyPath(t *testing.T) {
	store := ref.NewMemoryStore(0, 0)
	owner := ref.Scope{UserID: 1, ThreadID: "thread-a"}
	created, createErr := store.Create(context.Background(), owner, ref.Plan{Op: "filter_assets"}, "test", "", []uuid.UUID{uuid.New(), uuid.New()}, false)
	require.Nil(t, createErr)

	ctx := httpx.WithPrincipal(context.Background(), &auth.UserResponse{UserID: 1})
	got, err := resolveRef(ctx, Deps{Refs: store}, created.ID, "thread-a")
	require.NoError(t, err)
	require.Equal(t, created.ID, got.ID)
	require.Equal(t, 2, got.Count())
}

// A pin is reachable only by its owner: another user's pin is the same 404
// as a missing one.
func TestPinsAreOwnerScoped(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	directory := t.TempDir()
	require.NoError(t, os.Chmod(directory, 0o700))
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(directory, "pins.sqlite3")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close(context.Background())) })
	require.NoError(t, database.Migrate(ctx))
	_, err = database.SQL.ExecContext(ctx, `
		INSERT INTO users (user_id, username, password, created_at, updated_at, display_name, role, webauthn_user_handle)
		VALUES (1, 'owner', 'unused', 1, 1, 'Owner', 'user', x'01'), (2, 'other', 'unused', 1, 1, 'Other', 'user', x'02')`)
	require.NoError(t, err)
	pin, err := database.Queries.CreateAgentPin(ctx, repo.CreateAgentPinParams{
		UserID: 1, Title: "Kyoto", Widget: "cover_card", Mode: pins.ModeFrozen,
		Plan: dbtypes.JSON(`{}`), AssetIds: dbtypes.UUIDs{}, LayoutW: 4, LayoutH: 4, PinID: uuid.New(),
	})
	require.NoError(t, err)
	libraries := core.NewAuthorizedLibraryFactory(database.Queries, nil, database.Reader)
	deps := Deps{Libraries: libraries, Pins: pins.NewService(database.Queries, ref.NewMemoryStore(0, 0), libraries)}
	base := "/api/v1/agent/pins/" + pin.PinID.String()

	owner := newAPI(t, deps, 1)
	response := owner.Get(base + "/assets")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.JSONEq(t, `{"assets":[],"total":0,"pagination":{"limit":50,"offset":0}}`, response.Body.String())

	other := newAPI(t, deps, 2)
	for _, path := range []string{base, base + "/assets"} {
		require.Equal(t, http.StatusNotFound, other.Get(path).Code, path)
	}
	require.Equal(t, http.StatusNotFound, other.Get("/api/v1/agent/pins/not-a-uuid").Code)
	list := other.Get("/api/v1/agent/pins")
	require.Equal(t, http.StatusOK, list.Code)
	require.JSONEq(t, `[]`, list.Body.String())
}

// A ref or pin page serves Assets in the asset wall's wire shape: the
// Agent's Asset, converted to assets.Asset, renders exactly the bytes the
// wall built from the same row before the stopgap row mapper went (B13i;
// captured from the former assetquery.RowToAssetDTO).
func TestToAssetDTOMatchesTheAssetWall(t *testing.T) {
	owner := int32(3)
	width, height, offset, rating := int64(4000), int64(3000), int64(540), int64(4)
	duration, lat, lon := 1.5, 35.0, 135.7
	uploaded := time.Date(2024, 5, 2, 8, 0, 0, 0, time.UTC)
	taken := time.Date(2024, 5, 1, 9, 30, 0, 0, time.UTC)
	full := repo.Asset{
		AssetID: uuid.MustParse("66666666-6666-6666-6666-666666666666"), OwnerID: &owner,
		ContentID: uuid.MustParse("77777777-7777-7777-7777-777777777777"), Type: "PHOTO",
		OriginalFilename: "IMG_1.NEF", MimeType: "image/x-nikon-nef", Width: &width, Height: &height,
		Duration: &duration, UploadTime: dbtypes.NewTimestamp(uploaded), TakenTime: dbtypes.NewTimestamp(taken),
		CaptureOffsetMinutes: &offset, LifecycleState: "active", SpecificMetadata: []byte(`{"camera_model":"Z8"}`),
		Rating: &rating, Liked: true, Status: dbtypes.JSON(`{"state":"complete"}`), GpsLatitude: &lat, GpsLongitude: &lon,
	}
	sparse := repo.Asset{
		AssetID:   uuid.MustParse("88888888-8888-8888-8888-888888888888"),
		ContentID: uuid.MustParse("99999999-9999-9999-9999-999999999999"), Type: "VIDEO", LifecycleState: "missing",
	}
	cases := map[string]struct {
		row  repo.Asset
		wire string
	}{
		"full":   {full, `{"asset_id":"66666666-6666-6666-6666-666666666666","owner_id":3,"content_id":"77777777-7777-7777-7777-777777777777","type":"PHOTO","original_filename":"IMG_1.NEF","mime_type":"image/x-nikon-nef","width":4000,"height":3000,"duration":1.5,"upload_time":"2024-05-02T08:00:00Z","taken_time":"2024-05-01T09:30:00Z","capture_offset_minutes":540,"gps_latitude":35,"gps_longitude":135.7,"rating":4,"liked":true,"lifecycle_state":"active","specific_metadata":{"camera_model":"Z8"},"status":{"state":"processing"}}`},
		"sparse": {sparse, `{"asset_id":"88888888-8888-8888-8888-888888888888","owner_id":null,"content_id":"99999999-9999-9999-9999-999999999999","type":"VIDEO","original_filename":"","mime_type":"","width":null,"height":null,"duration":null,"upload_time":"0001-01-01T00:00:00Z","liked":false,"lifecycle_state":"missing","specific_metadata":null,"status":{"state":"processing"}}`},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			row := tc.row
			asset := core.Asset{
				AssetID: row.AssetID, OwnerID: row.OwnerID, ContentID: row.ContentID, Type: row.Type,
				OriginalFilename: row.OriginalFilename, MimeType: row.MimeType, Width: row.Width,
				Height: row.Height, Duration: row.Duration, CaptureOffsetMinutes: row.CaptureOffsetMinutes,
				GPSLatitude: row.GpsLatitude, GPSLongitude: row.GpsLongitude, Rating: row.Rating,
				Liked: row.Liked, LifecycleState: row.LifecycleState, SpecificMetadata: row.SpecificMetadata,
				Status: row.Status,
			}
			if row.UploadTime.Valid {
				asset.UploadTime = row.UploadTime.Time
			}
			if row.TakenTime.Valid {
				takenTime := row.TakenTime.Time
				asset.TakenTime = &takenTime
			}
			got, err := json.Marshal(assetquery.ToAssetDTO(assets.Asset(asset)))
			require.NoError(t, err)
			require.Equal(t, tc.wire, string(got))
		})
	}
}
