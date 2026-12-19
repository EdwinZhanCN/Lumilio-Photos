package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const (
	modeReplay = "replay"
	modeRecord = "record"

	// builtinModelID identifies the deterministic no-fixture fallback, so an
	// E2E stack without recorded fixtures behaves exactly as before.
	builtinModelID = "lumilio-e2e-deterministic"
	// builtinSpace is the embedding space of the builtin text and image
	// embeddings; builtinFaceSpace is that of builtin face embeddings.
	builtinSpace     = "lumilio-e2e-deterministic/v1"
	builtinFaceSpace = "lumilio-e2e-face/v1"
	builtinLabelSet  = "lumilio-e2e"

	// forwardPartBytes keeps forwarded upstream messages under the default
	// gRPC 4 MiB message ceiling.
	forwardPartBytes = 1 << 20
)

// metrics counts per-contract requests, fixture hits/misses, recordings, and
// injected failures.
type metrics struct {
	mu       sync.Mutex
	requests map[string]uint64
	hits     map[string]uint64
	misses   map[string]uint64
	recorded map[string]uint64
	injected map[string]uint64
}

func newMetrics() *metrics {
	return &metrics{
		requests: map[string]uint64{},
		hits:     map[string]uint64{},
		misses:   map[string]uint64{},
		recorded: map[string]uint64{},
		injected: map[string]uint64{},
	}
}

func (m *metrics) bump(counts map[string]uint64, contract string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts[contract]++
}

func snapshotCounts(m map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (m *metrics) snapshot(mode string, fixturesLoaded int) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{
		"mode":              mode,
		"fixtures_loaded":   fixturesLoaded,
		"requests":          snapshotCounts(m.requests),
		"fixture_hits":      snapshotCounts(m.hits),
		"fixture_misses":    snapshotCounts(m.misses),
		"recorded":          snapshotCounts(m.recorded),
		"injected_failures": snapshotCounts(m.injected),
	}
}

type faultInjector struct {
	mu    sync.Mutex
	armed map[string]uint64
}

func newFaultInjector() *faultInjector {
	return &faultInjector{armed: map[string]uint64{}}
}

func (f *faultInjector) arm(contract string, count uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed[contract] += count
}

func (f *faultInjector) consume(contract string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.armed[contract] == 0 {
		return false
	}
	f.armed[contract]--
	if f.armed[contract] == 0 {
		delete(f.armed, contract)
	}
	return true
}

func (f *faultInjector) snapshot() map[string]uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return snapshotCounts(f.armed)
}

func metricsHandler(server *nodeServer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		snapshot := server.metrics.snapshot(server.mode, server.store.size())
		snapshot["armed_failures"] = server.faults.snapshot()
		_ = json.NewEncoder(w).Encode(snapshot)
	})
	mux.HandleFunc("POST /fail-next", func(w http.ResponseWriter, r *http.Request) {
		if server.mode != modeReplay {
			http.Error(w, "failure injection is replay-only", http.StatusConflict)
			return
		}
		var request struct {
			Contract string `json:"contract"`
			Count    uint64 `json:"count"`
		}
		decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, "invalid failure request", http.StatusBadRequest)
			return
		}
		request.Contract = strings.TrimSpace(request.Contract)
		if request.Count == 0 {
			request.Count = 1
		}
		if request.Contract == "" || request.Count > 100 {
			http.Error(w, "contract is required and count must be at most 100", http.StatusBadRequest)
			return
		}
		server.faults.arm(request.Contract, request.Count)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"contract": request.Contract, "count": request.Count,
		})
	})
	return mux
}

// nodeServer is a Home Native node. Replay answers from fixtures and builtin
// results; record forwards every invocation to a real node and persists it.
type nodeServer struct {
	pb.UnimplementedHomeNativeServer
	healthpb.UnimplementedHealthServer
	mode    string
	strict  bool
	store   *fixtureStore
	metrics *metrics
	faults  *faultInjector

	// record mode only
	upstream       pb.HomeNativeClient
	upstreamHealth healthpb.HealthClient
	upstreamAddr   string
}

func newReplayServer(store *fixtureStore, strict bool) *nodeServer {
	return &nodeServer{
		mode: modeReplay, strict: strict, store: store,
		metrics: newMetrics(), faults: newFaultInjector(),
	}
}

func newRecordServer(store *fixtureStore, conn grpc.ClientConnInterface, upstreamAddr string) *nodeServer {
	return &nodeServer{
		mode: modeRecord, store: store, metrics: newMetrics(), faults: newFaultInjector(),
		upstream: pb.NewHomeNativeClient(conn), upstreamHealth: healthpb.NewHealthClient(conn),
		upstreamAddr: upstreamAddr,
	}
}

// builtinOfferings are the deterministic offerings advertised for contracts
// without recorded fixtures. Every one is the default for its contract and
// runs on the CPU.
func builtinOfferings() []*pb.Offering {
	model := func() *pb.ModelRef { return &pb.ModelRef{Id: builtinModelID, Revision: "1"} }
	images := []string{"image/jpeg", "image/png", "image/webp"}
	attributes := func(pairs ...string) map[string]string {
		out := map[string]string{homenative.AttrExecDevice: homenative.ExecDeviceCPU}
		for i := 0; i < len(pairs); i += 2 {
			out[pairs[i]] = pairs[i+1]
		}
		return out
	}
	embedding := []string{homenative.AttrEmbeddingSpace, builtinSpace, homenative.AttrEmbeddingDim, "768"}
	return []*pb.Offering{
		{Contract: homenative.ContractEmbedText, Model: model(), IsDefault: true, Accepts: []string{"text/plain"}, Attributes: attributes(embedding...)},
		{Contract: homenative.ContractEmbedImage, Model: model(), IsDefault: true, Accepts: images, Attributes: attributes(append(embedding, homenative.AttrImageScores, "aesthetic")...)},
		{Contract: homenative.ContractClassifyImage, Model: model(), IsDefault: true, Accepts: images, Attributes: attributes(
			homenative.AttrClassifyDomain, "species", homenative.AttrClassifyLabelSet, builtinLabelSet,
		)},
		{Contract: homenative.ContractFaceRecognize, Model: model(), IsDefault: true, Accepts: images, Attributes: attributes(
			homenative.AttrEmbeddingSpace, builtinFaceSpace, homenative.AttrEmbeddingDim, "512",
		)},
		{Contract: homenative.ContractOCR, Model: model(), IsDefault: true, Accepts: images, Attributes: attributes()},
	}
}

// advertisedOfferings overlays the recorded offerings on the builtin set per
// contract: a recorded contract advertises exactly what the recording node
// advertised, and every other contract keeps its deterministic builtin
// offering, so its fallback responses stay consistent with what it claims.
func (s *nodeServer) advertisedOfferings() []*pb.Offering {
	recorded := s.store.recordedOfferings()
	advertised := make([]*pb.Offering, 0, len(recorded)+5)
	for _, builtin := range builtinOfferings() {
		if !offersContract(recorded, builtin.GetContract()) {
			advertised = append(advertised, builtin)
		}
	}
	return append(advertised, recorded...)
}

func (s *nodeServer) descriptor() *pb.NodeDescriptor {
	return &pb.NodeDescriptor{
		InstanceId: "fakelumen", Generation: 1, ProtocolVersion: "2.0",
		Node:      &pb.NodeInfo{Name: "fakelumen", Software: "fakelumen (" + s.mode + ")"},
		Offerings: s.advertisedOfferings(),
	}
}

// Describe serves the replay descriptor. In record mode it relays the
// upstream descriptors and persists the offerings of recorded contracts.
func (s *nodeServer) Describe(request *pb.DescribeRequest, stream grpc.ServerStreamingServer[pb.NodeDescriptor]) error {
	if s.mode == modeRecord {
		upstream, err := s.upstream.Describe(stream.Context(), request)
		if err != nil {
			return err
		}
		for {
			descriptor, err := upstream.Recv()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := s.store.setUpstream(descriptor.GetOfferings(), s.upstreamAddr); err != nil {
				return status.Errorf(codes.Internal, "persist offerings: %v", err)
			}
			if err := stream.Send(descriptor); err != nil {
				return err
			}
		}
	}
	if err := stream.Send(s.descriptor()); err != nil || !request.GetWatch() {
		return err
	}
	<-stream.Context().Done()
	return nil
}

// Check is local in replay mode. In record mode it proxies the upstream
// node, so the Compose healthcheck holds the stack until the recording chain
// is actually usable.
func (s *nodeServer) Check(ctx context.Context, request *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	if service := request.GetService(); service != "" && service != homenative.HealthService {
		return nil, status.Errorf(codes.NotFound, "unknown service %q", service)
	}
	if s.mode == modeRecord {
		return s.upstreamHealth.Check(ctx, request)
	}
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

// invocation is one assembled Invoke request.
type invocation struct {
	header *pb.RequestHeader
	body   []byte
}

// invocationResult is one complete Invoke response.
type invocationResult struct {
	model       *pb.ModelRef
	contentType string
	items       [][]byte
}

func (s *nodeServer) Invoke(stream grpc.BidiStreamingServer[pb.InvokeRequest, pb.InvokeResponse]) error {
	request, err := receiveInvocation(stream)
	if err != nil {
		return err
	}
	contract := request.header.GetContract()
	s.metrics.bump(s.metrics.requests, contract)

	var result *invocationResult
	if s.mode == modeRecord {
		result, err = s.record(stream.Context(), request)
	} else {
		result, err = s.replay(request)
	}
	if err != nil {
		return err
	}
	return sendResult(stream, result)
}

func (s *nodeServer) replay(request *invocation) (*invocationResult, error) {
	contract := request.header.GetContract()
	if s.faults.consume(contract) {
		s.metrics.bump(s.metrics.injected, contract)
		return nil, status.Errorf(codes.Unavailable, "controlled one-shot failure for contract %q", contract)
	}
	offering, err := s.offeringFor(request.header)
	if err != nil {
		return nil, err
	}
	digest := bodyDigest(request.body)
	if record, ok := s.store.lookup(contract, digest); ok {
		items, err := record.responseItems()
		if err != nil {
			return nil, status.Errorf(codes.Internal, "decode fixture: %v", err)
		}
		s.metrics.bump(s.metrics.hits, contract)
		model := record.model()
		if model == nil {
			model = offering.GetModel()
		}
		return &invocationResult{model: model, contentType: record.ResponseContentType, items: items}, nil
	}

	s.metrics.bump(s.metrics.misses, contract)
	if s.strict {
		return nil, status.Errorf(codes.NotFound, "no fixture for contract %q body sha256=%s; re-record fixtures", contract, digest)
	}
	item, err := builtinResult(contract)
	if err != nil {
		return nil, err
	}
	return &invocationResult{model: offering.GetModel(), contentType: "application/json", items: [][]byte{item}}, nil
}

// offeringFor resolves the advertised offering a request names, or the
// contract's default when the request names no model.
func (s *nodeServer) offeringFor(header *pb.RequestHeader) (*pb.Offering, error) {
	var fallback *pb.Offering
	for _, offering := range s.advertisedOfferings() {
		if offering.GetContract() != header.GetContract() {
			continue
		}
		if header.GetModel().GetId() == "" {
			if offering.GetIsDefault() || fallback == nil {
				fallback = offering
			}
			continue
		}
		if proto.Equal(offering.GetModel(), header.GetModel()) || (header.GetModel().GetRevision() == "" &&
			offering.GetModel().GetId() == header.GetModel().GetId()) {
			return offering, nil
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, status.Errorf(codes.NotFound, "no offering for contract %q model %q", header.GetContract(), header.GetModel().GetId())
}

// builtinResult is the deterministic no-fixture fallback per contract.
// Embeddings are the historical constant vector. OCR returns two stable lines
// for the dedicated Agent runtime path; other contracts return valid empty
// results so a partially recorded fixture set degrades visibly instead of
// failing pipelines.
func builtinResult(contract string) ([]byte, error) {
	switch contract {
	case homenative.ContractEmbedText:
		return json.Marshal(homenative.Embedding{Vector: builtinVector(), Space: builtinSpace})
	case homenative.ContractEmbedImage:
		return json.Marshal(homenative.Embedding{Vector: builtinVector(), Space: builtinSpace})
	case homenative.ContractClassifyImage:
		return json.Marshal(homenative.Classification{Labels: []homenative.Label{}, LabelSet: builtinLabelSet})
	case homenative.ContractFaceRecognize:
		return json.Marshal(homenative.Faces{Faces: []homenative.Face{}, Space: builtinFaceSpace})
	case homenative.ContractOCR:
		return json.Marshal(homenative.TextRegions{Regions: []homenative.TextRegion{
			{Text: "Lumilio OCR first line", Confidence: 0.41, Polygon: [][2]float32{{0, 0}, {100, 0}, {100, 20}, {0, 20}}},
			{Text: "Lumilio OCR second line", Confidence: 0.99, Polygon: [][2]float32{{0, 30}, {140, 30}, {140, 50}, {0, 50}}},
		}})
	default:
		return nil, status.Errorf(codes.NotFound, "unsupported contract %q", contract)
	}
}

func builtinVector() []float32 {
	vector := make([]float32, 768)
	vector[0] = 1
	return vector
}

func (s *nodeServer) record(ctx context.Context, request *invocation) (*invocationResult, error) {
	result, err := s.forwardUpstream(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := s.store.put(newFixtureRecord(request, result)); err != nil {
		return nil, status.Errorf(codes.Internal, "write fixture: %v", err)
	}
	s.metrics.bump(s.metrics.recorded, request.header.GetContract())
	return result, nil
}

// forwardUpstream replays the assembled request against the real node in
// bounded parts and collects the response items.
func (s *nodeServer) forwardUpstream(ctx context.Context, request *invocation) (*invocationResult, error) {
	upstream, err := s.upstream.Invoke(ctx)
	if err != nil {
		return nil, err
	}
	body := request.body
	for first := true; first || len(body) > 0; first = false {
		part := body[:min(len(body), forwardPartBytes)]
		body = body[len(part):]
		message := &pb.InvokeRequest{Body: part}
		if first {
			message.Header = request.header
		}
		if err := upstream.Send(message); err != nil {
			break // the upstream status arrives through Recv
		}
	}
	if err := upstream.CloseSend(); err != nil {
		return nil, err
	}
	result := &invocationResult{}
	for {
		message, err := upstream.Recv()
		if errors.Is(err, io.EOF) {
			if result.contentType == "" {
				return nil, status.Error(codes.Internal, "upstream closed without a response header")
			}
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		if header := message.GetHeader(); header != nil {
			result.model, result.contentType = header.GetModel(), header.GetContentType()
		}
		if len(message.GetBody()) > 0 {
			result.items = append(result.items, message.GetBody())
		}
	}
}

func receiveInvocation(stream grpc.BidiStreamingServer[pb.InvokeRequest, pb.InvokeResponse]) (*invocation, error) {
	request := &invocation{}
	for {
		message, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if request.header == nil {
			request.header = message.GetHeader()
			if request.header == nil {
				return nil, status.Error(codes.InvalidArgument, "the first message must carry the request header")
			}
		} else if message.GetHeader() != nil {
			return nil, status.Error(codes.InvalidArgument, "only the first message may carry a header")
		}
		request.body = append(request.body, message.GetBody()...)
	}
	if request.header.GetContract() == "" {
		return nil, status.Error(codes.InvalidArgument, "the request names no contract")
	}
	return request, nil
}

// sendResult writes the response header with the first item, then one item
// per message.
func sendResult(stream grpc.BidiStreamingServer[pb.InvokeRequest, pb.InvokeResponse], result *invocationResult) error {
	header := &pb.ResponseHeader{Model: result.model, ContentType: result.contentType}
	if len(result.items) == 0 {
		return stream.Send(&pb.InvokeResponse{Header: header})
	}
	for i, item := range slices.Clone(result.items) {
		message := &pb.InvokeResponse{Body: item}
		if i == 0 {
			message.Header = header
		}
		if err := stream.Send(message); err != nil {
			return err
		}
	}
	return nil
}
