package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	lumenconfig "github.com/edwinzhancn/lumen-sdk/pkg/config"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

// startNode serves a node (fakelumen or a test upstream) and returns its
// address.
func startNode(t *testing.T, node pb.HomeNativeServer, health healthpb.HealthServer) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterHomeNativeServer(server, node)
	if health != nil {
		healthpb.RegisterHealthServer(server, health)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

// photosClient is the SDK client Photos uses, pointed at one node.
func photosClient(t *testing.T, address string) *homenative.Client {
	t.Helper()
	client, err := homenative.NewClient(lumenconfig.DiscoveryConfig{
		Enabled: true, StaticNodes: []string{address}, ConnectTimeout: 5 * time.Second,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return client
}

func textRecord(t *testing.T, text string, vector []float32) *fixtureRecord {
	t.Helper()
	item, err := json.Marshal(homenative.Embedding{Vector: vector, Space: "recorded-space/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return &fixtureRecord{
		Contract: homenative.ContractEmbedText, BodySHA256: bodyDigest([]byte(text)), BodyBytes: len(text),
		ContentType: "text/plain; charset=utf-8", BodyText: text, Model: &fixtureModel{ID: "recorded-model"},
		ResponseContentType: "application/json", Items: []json.RawMessage{item},
	}
}

func TestFixtureStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := openFixtureDir(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	record := textRecord(t, "a red bicycle", []float32{0.25, 0.75})
	if err := store.put(record); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, recordsDirname, "hn.embed.text@1", record.BodySHA256+".json")); err != nil {
		t.Fatalf("record file: %v", err)
	}

	reloaded, err := loadFixtureStore(os.DirFS(dir))
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, ok := reloaded.lookup(homenative.ContractEmbedText, record.BodySHA256)
	if !ok {
		t.Fatal("recorded fixture did not survive a reload")
	}
	items, err := got.responseItems()
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %d, %v", len(items), err)
	}
	if got.BodyText != "a red bicycle" || got.model().GetId() != "recorded-model" {
		t.Fatalf("reloaded record = %+v", got)
	}
}

func TestFixtureStoreRejectsMisplacedRecords(t *testing.T) {
	dir := t.TempDir()
	record := textRecord(t, "misplaced", []float32{1})
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(dir, recordsDirname, "hn.ocr@1")
	if err := os.MkdirAll(wrong, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wrong, record.BodySHA256+".json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadFixtureStore(os.DirFS(dir)); err == nil {
		t.Fatal("a record under another contract's directory loaded")
	}
}

func TestReplayHitMissAndStrict(t *testing.T) {
	store, err := openFixtureDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.put(textRecord(t, "recorded query", []float32{0.6, 0.8})); err != nil {
		t.Fatal(err)
	}
	server := newReplayServer(store, false)
	client := photosClient(t, startNode(t, server, server))
	ctx := context.Background()

	hit, err := client.EmbedText(ctx, "recorded query", homenative.Selector{})
	if err != nil {
		t.Fatalf("hit: %v", err)
	}
	if hit.Space != "recorded-space/v1" || len(hit.Vector) != 2 || hit.Model.GetId() != "recorded-model" {
		t.Fatalf("hit = %+v", hit)
	}
	miss, err := client.EmbedText(ctx, "never recorded", homenative.Selector{})
	if err != nil {
		t.Fatalf("miss: %v", err)
	}
	if miss.Space != builtinSpace || len(miss.Vector) != 768 || miss.Vector[0] != 1 {
		t.Fatalf("miss should get the builtin embedding, got space %q with %d values", miss.Space, len(miss.Vector))
	}
	snapshot := server.metrics.snapshot(server.mode, store.size())
	if snapshot["fixture_hits"].(map[string]uint64)[homenative.ContractEmbedText] != 1 ||
		snapshot["fixture_misses"].(map[string]uint64)[homenative.ContractEmbedText] != 1 {
		t.Fatalf("metrics = %v", snapshot)
	}

	strict := newReplayServer(store, true)
	strictClient := photosClient(t, startNode(t, strict, strict))
	if _, err := strictClient.EmbedText(ctx, "never recorded", homenative.Selector{}); status.Code(err) != codes.NotFound {
		t.Fatalf("strict miss error = %v, want NotFound", err)
	}
}

func TestReplayControlledFailureIsConsumedExactlyOnce(t *testing.T) {
	store, err := loadFixtureStore(fs.FS(os.DirFS(t.TempDir())))
	if err != nil {
		t.Fatal(err)
	}
	server := newReplayServer(store, false)
	client := photosClient(t, startNode(t, server, server))

	request := httptest.NewRequest(http.MethodPost, "/fail-next", bytes.NewBufferString(
		`{"contract":"hn.ocr/1","count":1}`,
	))
	recorder := httptest.NewRecorder()
	metricsHandler(server).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("fail-next status = %d: %s", recorder.Code, recorder.Body)
	}

	image := []byte("RIFF\x00\x00\x00\x00WEBP")
	if _, err := client.OCR(context.Background(), image, "image/webp", homenative.Selector{}); status.Code(err) != codes.Unavailable {
		t.Fatalf("armed OCR error = %v, want Unavailable", err)
	}
	if _, err := client.OCR(context.Background(), image, "image/webp", homenative.Selector{}); err != nil {
		t.Fatalf("second OCR should succeed: %v", err)
	}
	if got := server.faults.snapshot(); len(got) != 0 {
		t.Fatalf("armed failures left after consumption: %v", got)
	}
}

func TestReplayBuiltinResultsDecodeAsContracts(t *testing.T) {
	store, err := loadFixtureStore(os.DirFS(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	server := newReplayServer(store, false)
	client := photosClient(t, startNode(t, server, server))
	ctx := context.Background()
	image := []byte("RIFF\x00\x00\x00\x00WEBP")

	embedding, err := client.EmbedImage(ctx, image, "image/webp", homenative.Selector{
		Attributes: map[string]string{homenative.AttrEmbeddingSpace: builtinSpace},
	})
	if err != nil || len(embedding.Vector) != 768 {
		t.Fatalf("image embedding = %+v, %v", embedding, err)
	}
	species, err := client.ClassifyImage(ctx, image, "image/webp", 3, homenative.Selector{
		Attributes: map[string]string{homenative.AttrClassifyDomain: "species"},
	})
	if err != nil || species.LabelSet != builtinLabelSet || len(species.Labels) != 0 {
		t.Fatalf("species = %+v, %v", species, err)
	}
	faces, err := client.RecognizeFaces(ctx, image, "image/webp", homenative.Selector{})
	if err != nil || faces.Space == "" || len(faces.Faces) != 0 {
		t.Fatalf("faces = %+v, %v", faces, err)
	}
	text, err := client.OCR(ctx, image, "image/webp", homenative.Selector{})
	if err != nil || len(text.Regions) != 2 || text.Regions[1].Text != "Lumilio OCR second line" {
		t.Fatalf("OCR = %+v, %v", text, err)
	}
	if model := text.Model.GetId(); model != builtinModelID {
		t.Fatalf("OCR model = %q, want %q", model, builtinModelID)
	}
}

func TestEmbeddedFixturesAdvertiseTheRecordedFaceOffering(t *testing.T) {
	embedded, err := fs.Sub(embeddedFixtures, "fixtures")
	if err != nil {
		t.Fatal(err)
	}
	store, err := loadFixtureStore(embedded)
	if err != nil {
		t.Fatalf("load embedded fixtures: %v", err)
	}
	if store.size() == 0 {
		t.Fatal("no embedded fixtures")
	}
	server := newReplayServer(store, false)
	contracts := map[string]*pb.Offering{}
	for _, offering := range server.descriptor().GetOfferings() {
		if contracts[offering.GetContract()] != nil {
			t.Fatalf("%s is offered twice", offering.GetContract())
		}
		contracts[offering.GetContract()] = offering
	}
	if len(contracts) != 5 {
		t.Fatalf("offered contracts = %d, want 5", len(contracts))
	}
	face := contracts[homenative.ContractFaceRecognize]
	if face.GetModel().GetId() != "yunet-sface" || face.GetAttributes()[homenative.AttrEmbeddingSpace] == "" {
		t.Fatalf("face offering = %v", face)
	}
	if contracts[homenative.ContractEmbedImage].GetModel().GetId() != builtinModelID {
		t.Fatal("an unrecorded contract lost its builtin offering")
	}

	// Every recorded item decodes as the contract result Photos reads.
	for _, record := range store.records {
		items, err := record.responseItems()
		if err != nil || len(items) != 1 {
			t.Fatalf("%s: items = %d, %v", record.BodySHA256, len(items), err)
		}
		var faces homenative.Faces
		if err := json.Unmarshal(items[0], &faces); err != nil {
			t.Fatalf("%s: %v", record.BodySHA256, err)
		}
		if faces.Space != face.GetAttributes()[homenative.AttrEmbeddingSpace] {
			t.Fatalf("%s: space %q differs from the offering", record.BodySHA256, faces.Space)
		}
		for _, detected := range faces.Faces {
			if detected.Box.Width <= 0 || detected.Box.Height <= 0 || len(detected.Embedding) != 128 || len(detected.Landmarks) != 5 {
				t.Fatalf("%s: face = box %+v, %d landmarks, %d values", record.BodySHA256, detected.Box, len(detected.Landmarks), len(detected.Embedding))
			}
		}
	}
}

func TestHealthCheckProbesTheNode(t *testing.T) {
	store, err := loadFixtureStore(os.DirFS(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	server := newReplayServer(store, false)
	if err := runHealthCheck(startNode(t, server, server)); err != nil {
		t.Fatalf("health check: %v", err)
	}
}

// recordingUpstream is the stand-in real node: embeddings derived from the
// body, answered in two messages for a two-item response, and a descriptor
// with an unrecorded face offering.
type recordingUpstream struct {
	pb.UnimplementedHomeNativeServer
	healthpb.UnimplementedHealthServer
}

func (u *recordingUpstream) Describe(request *pb.DescribeRequest, stream grpc.ServerStreamingServer[pb.NodeDescriptor]) error {
	err := stream.Send(&pb.NodeDescriptor{
		InstanceId: "upstream", ProtocolVersion: "2.0",
		Offerings: []*pb.Offering{
			{Contract: homenative.ContractEmbedText, Model: &pb.ModelRef{Id: "upstream-text-model"}, IsDefault: true,
				Attributes: map[string]string{homenative.AttrEmbeddingSpace: "upstream/v1", homenative.AttrEmbeddingDim: "2"}},
			{Contract: homenative.ContractFaceRecognize, Model: &pb.ModelRef{Id: "upstream-face-model"}, IsDefault: true,
				Attributes: map[string]string{homenative.AttrEmbeddingSpace: "upstream-face/v1", homenative.AttrEmbeddingDim: "2"}},
		},
	})
	if err != nil || !request.GetWatch() {
		return err
	}
	<-stream.Context().Done()
	return nil
}

func (u *recordingUpstream) Invoke(stream grpc.BidiStreamingServer[pb.InvokeRequest, pb.InvokeResponse]) error {
	request, err := receiveInvocation(stream)
	if err != nil {
		return err
	}
	var item []byte
	switch request.header.GetContract() {
	case homenative.ContractEmbedText:
		item, err = json.Marshal(homenative.Embedding{Vector: []float32{float32(len(request.body)), 42}, Space: "upstream/v1"})
	case homenative.ContractFaceRecognize:
		item, err = json.Marshal(homenative.Faces{Faces: []homenative.Face{}, Space: "upstream-face/v1"})
	default:
		return status.Error(codes.NotFound, "unsupported contract")
	}
	if err != nil {
		return err
	}
	return stream.Send(&pb.InvokeResponse{
		Header: &pb.ResponseHeader{Model: request.header.GetModel(), ContentType: "application/json"}, Body: item,
	})
}

func (u *recordingUpstream) Check(context.Context, *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

func TestRecordProxyPersistsAndReplays(t *testing.T) {
	upstream := &recordingUpstream{}
	upstreamAddress := startNode(t, upstream, upstream)
	conn, err := grpc.NewClient(upstreamAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	dir := t.TempDir()
	store, err := openFixtureDir(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	recorder := newRecordServer(store, conn, "upstream-test")
	recorderAddress := startNode(t, recorder, recorder)
	if err := runHealthCheck(recorderAddress); err != nil {
		t.Fatalf("record-mode health should proxy the upstream: %v", err)
	}
	client := photosClient(t, recorderAddress)
	ctx := context.Background()

	query := "golden retriever on a beach"
	recorded, err := client.EmbedText(ctx, query, homenative.Selector{})
	if err != nil {
		t.Fatalf("record invoke: %v", err)
	}
	if recorded.Space != "upstream/v1" || recorded.Model.GetId() != "upstream-text-model" {
		t.Fatalf("record mode must stream the real upstream answer, got %+v", recorded)
	}
	fixturePath := filepath.Join(dir, recordsDirname, "hn.embed.text@1", bodyDigest([]byte(query))+".json")
	if _, err := os.Stat(fixturePath); err != nil {
		t.Fatalf("fixture file should be written: %v", err)
	}

	replayStore, err := openFixtureDir(dir)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	// Only text embedding has a recorded fixture, so only its upstream
	// offering is persisted; the unrecorded upstream face offering is not.
	if offerings := replayStore.recordedOfferings(); len(offerings) != 1 || offerings[0].GetContract() != homenative.ContractEmbedText {
		t.Fatalf("manifest should persist only recorded contracts, got %v", offerings)
	}
	replay := newReplayServer(replayStore, true)
	replayClient := photosClient(t, startNode(t, replay, replay))
	replayed, err := replayClient.EmbedText(ctx, query, homenative.Selector{
		Attributes: map[string]string{homenative.AttrEmbeddingSpace: "upstream/v1"},
	})
	if err != nil {
		t.Fatalf("strict replay of a recorded body must hit: %v", err)
	}
	if replayed.Space != recorded.Space || replayed.Vector[0] != recorded.Vector[0] || replayed.Model.GetId() != "upstream-text-model" {
		t.Fatalf("replayed %+v differs from recorded %+v", replayed, recorded)
	}
	assertOfferingModel(t, replay, homenative.ContractFaceRecognize, builtinModelID)

	// Recording the first face fixture persists the face offering.
	if _, err := client.RecognizeFaces(ctx, []byte("portrait"), "image/webp", homenative.Selector{}); err != nil {
		t.Fatalf("record face invoke: %v", err)
	}
	reloaded, err := openFixtureDir(dir)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	reloadedReplay := newReplayServer(reloaded, false)
	assertOfferingModel(t, reloadedReplay, homenative.ContractFaceRecognize, "upstream-face-model")
	assertOfferingModel(t, reloadedReplay, homenative.ContractOCR, builtinModelID)
	if got := len(reloadedReplay.advertisedOfferings()); got != 5 {
		t.Fatalf("replay should advertise one offering per contract, got %d", got)
	}
}

func assertOfferingModel(t *testing.T, server *nodeServer, contract, model string) {
	t.Helper()
	for _, offering := range server.advertisedOfferings() {
		if offering.GetContract() == contract {
			if offering.GetModel().GetId() != model {
				t.Fatalf("%s is offered by %q, want %q", contract, offering.GetModel().GetId(), model)
			}
			return
		}
	}
	t.Fatalf("%s is not offered", contract)
}

func TestReceiveInvocationRejectsAHeaderlessStart(t *testing.T) {
	store, err := loadFixtureStore(os.DirFS(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	server := newReplayServer(store, false)
	conn, err := grpc.NewClient(startNode(t, server, nil), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	stream, err := pb.NewHomeNativeClient(conn).Invoke(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&pb.InvokeRequest{Body: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(); status.Code(err) != codes.InvalidArgument || errors.Is(err, io.EOF) {
		t.Fatalf("headerless invoke error = %v, want InvalidArgument", err)
	}
}
