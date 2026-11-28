package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
	"google.golang.org/grpc"

	"server/config"
	"server/internal/media/imagesource"
)

func TestNewLumenServiceFromAppConfigDisabled(t *testing.T) {
	svc, err := NewLumenServiceFromAppConfig(config.LumenConfig{DiscoveryEnabled: false, DiscoveryMDNSEnabled: true}, nil)
	if err != nil {
		t.Fatalf("disabled config must not fail boot: %v", err)
	}
	ctx := context.Background()
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("disabled Start: %v", err)
	}
	for _, task := range LumenTasks {
		if svc.IsTaskAvailable(task) {
			t.Fatalf("disabled service reports %s as available", task)
		}
	}
	if _, err := svc.SemanticTextEmbed(ctx, "q", ""); !errors.Is(err, ErrLumenDisabled) {
		t.Fatalf("SemanticTextEmbed error = %v, want ErrLumenDisabled", err)
	}
	if _, err := svc.SemanticImageEmbed(ctx, nil, ""); !errors.Is(err, ErrLumenDisabled) {
		t.Fatalf("SemanticImageEmbed error = %v, want ErrLumenDisabled", err)
	}
	if snapshot := svc.RuntimeSnapshot(); snapshot.DiscoveryState != discovery.BackendDisabled || len(snapshot.Nodes) != 0 {
		t.Fatalf("disabled runtime snapshot = %+v", snapshot)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("disabled Close: %v", err)
	}
}

func TestBuildLumenDiscoveryConfigMapsAppFields(t *testing.T) {
	got := buildLumenDiscoveryConfig(config.LumenConfig{
		DiscoveryEnabled: true, DiscoveryMDNSEnabled: false, DiscoveryHubURL: " http://gw:5866 ",
		DiscoveryStaticNodes: []string{"10.0.0.5:50051"}, DiscoveryServiceType: "_test._tcp", DiscoveryDomain: "example",
		DeploymentID: "manifest-deployment", ResolveTimeout: time.Second, ConnectTimeout: 2 * time.Second,
		ScanInterval: 5 * time.Second,
	})
	if len(got.StaticNodes) != 1 || got.StaticNodes[0] != "10.0.0.5:50051" {
		t.Fatalf("StaticNodes = %v, want [10.0.0.5:50051]", got.StaticNodes)
	}
	if !got.Enabled || got.MDNSEnabled || got.BrokerURL != "http://gw:5866" {
		t.Fatalf("source fields did not map exactly: %+v", got)
	}
	if got.ServiceType != "_test._tcp" || got.Domain != "example" || got.DeploymentID != "manifest-deployment" ||
		got.ResolveTimeout != time.Second || got.ConnectTimeout != 2*time.Second || got.ScanInterval != 5*time.Second {
		t.Fatalf("discovery fields did not map exactly: %+v", got)
	}
}

func TestBuildLumenDiscoveryConfigIgnoresAmbientSDKEnv(t *testing.T) {
	t.Setenv("LUMEN_DISCOVERY_DEPLOYMENT_ID", "unit-test-deployment")
	t.Setenv("LUMEN_DISCOVERY_MDNS_ENABLED", "false")

	got := buildLumenDiscoveryConfig(config.LumenConfig{
		DiscoveryEnabled: true, DiscoveryMDNSEnabled: true, DeploymentID: "manifest-deployment",
	})
	if got.DeploymentID != "manifest-deployment" || !got.MDNSEnabled {
		t.Fatalf("ambient env changed manifest values: %+v", got)
	}
}

// photosNode is a Home Native node that answers each Photos contract with a
// fixed result and records the headers it received.
type photosNode struct {
	pb.UnimplementedHomeNativeServer
	descriptor *pb.NodeDescriptor

	mu      sync.Mutex
	headers []*pb.RequestHeader
}

func (n *photosNode) Describe(_ *pb.DescribeRequest, stream grpc.ServerStreamingServer[pb.NodeDescriptor]) error {
	if err := stream.Send(n.descriptor); err != nil {
		return err
	}
	<-stream.Context().Done()
	return nil
}

func (n *photosNode) Invoke(stream grpc.BidiStreamingServer[pb.InvokeRequest, pb.InvokeResponse]) error {
	var header *pb.RequestHeader
	for {
		message, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if header == nil {
			header = message.GetHeader()
		}
	}
	n.mu.Lock()
	n.headers = append(n.headers, header)
	n.mu.Unlock()
	results := map[string]any{
		homenative.ContractEmbedImage: homenative.Embedding{
			Vector: []float32{0.6, 0.8}, Space: "siglip2/v1", Scores: map[string]float32{"aesthetic": 5.5},
		},
		homenative.ContractClassifyImage: homenative.Classification{
			Labels: []homenative.Label{{Label: "Cardinalis cardinalis", Score: 0.9}}, LabelSet: "tol",
		},
		homenative.ContractFaceRecognize: homenative.Faces{Space: "sface/v1", Faces: []homenative.Face{{
			Box: homenative.Box{X: 10, Y: 20, Width: 30, Height: 40}, Confidence: 0.9,
			Landmarks: [][2]float32{{1, 2}, {3, 4}}, Embedding: []float32{1, 0},
		}}},
		homenative.ContractOCR: homenative.TextRegions{Regions: []homenative.TextRegion{{
			Text: "EXIT", Confidence: 0.97, Polygon: [][2]float32{{10.4, 12}, {80, 12}, {80, 40.6}, {10, 40}},
		}}},
	}
	body, err := json.Marshal(results[header.GetContract()])
	if err != nil {
		return err
	}
	return stream.Send(&pb.InvokeResponse{
		Header: &pb.ResponseHeader{Model: header.GetModel(), ContentType: "application/json"}, Body: body,
	})
}

func startPhotosNode(t *testing.T, offerings ...*pb.Offering) (*photosNode, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	node := &photosNode{descriptor: &pb.NodeDescriptor{
		InstanceId: "photos-node", ProtocolVersion: "2.0", Offerings: offerings,
		Node: &pb.NodeInfo{Name: "photos-node", Software: "test/1"},
	}}
	server := grpc.NewServer()
	pb.RegisterHomeNativeServer(server, node)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return node, listener.Addr().String()
}

func TestLumenServiceRunsPhotosTasksOnHomeNativeContracts(t *testing.T) {
	offering := func(contract, model string, attributes map[string]string) *pb.Offering {
		return &pb.Offering{Contract: contract, Model: &pb.ModelRef{Id: model}, IsDefault: true, Attributes: attributes}
	}
	node, address := startPhotosNode(t,
		offering(homenative.ContractEmbedImage, "siglip2", map[string]string{homenative.AttrEmbeddingSpace: "siglip2/v1"}),
		offering(homenative.ContractClassifyImage, "imagenet", map[string]string{homenative.AttrClassifyDomain: "objects"}),
		offering(homenative.ContractClassifyImage, "bioclip-2", map[string]string{homenative.AttrClassifyDomain: "species"}),
		offering(homenative.ContractFaceRecognize, "sface", map[string]string{homenative.AttrEmbeddingSpace: "sface/v1"}),
		offering(homenative.ContractOCR, "ppocr", nil),
	)
	svc, err := NewLumenService(buildLumenDiscoveryConfig(config.LumenConfig{
		DiscoveryEnabled: true, DiscoveryStaticNodes: []string{address}, ConnectTimeout: 5 * time.Second,
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	ctx := context.Background()
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}

	for task, want := range map[string]bool{
		LumenTaskSemanticImageEmbed: true, LumenTaskSemanticTextEmbed: false, LumenTaskSpeciesClassify: true,
		LumenTaskOCR: true, LumenTaskFaceRecognition: true,
	} {
		if got := svc.IsTaskAvailable(task); got != want {
			t.Errorf("IsTaskAvailable(%s) = %v, want %v", task, got, want)
		}
	}

	image, err := imagesource.NewMLImage([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "))
	if err != nil {
		t.Fatal(err)
	}
	embedding, err := svc.SemanticImageEmbed(ctx, image, "siglip2/v1")
	if err != nil {
		t.Fatalf("SemanticImageEmbed: %v", err)
	}
	if score, ok := AestheticScore(embedding); !ok || score != 5.5 || embedding.Space != "siglip2/v1" {
		t.Fatalf("embedding = %+v", embedding)
	}
	if _, err := svc.SemanticImageEmbed(ctx, image, "other/v1"); err == nil {
		t.Fatal("an embedding pinned to an unoffered space succeeded")
	}

	species, err := svc.SpeciesClassify(ctx, image, 3)
	if err != nil {
		t.Fatalf("SpeciesClassify: %v", err)
	}
	if species.Model.GetId() != "bioclip-2" || len(species.Labels) != 1 {
		t.Fatalf("species classification = %+v", species)
	}

	faces, err := svc.FaceRecognition(ctx, image)
	if err != nil {
		t.Fatalf("FaceRecognition: %v", err)
	}
	box, err := faceBoundingBox(faces.Faces[0].Box)
	if err != nil || box.X1 != 10 || box.Y1 != 20 || box.X2 != 40 || box.Y2 != 60 || faces.Space != "sface/v1" {
		t.Fatalf("face box = %+v (%v) in space %q", box, err, faces.Space)
	}

	text, err := svc.OCR(ctx, image)
	if err != nil {
		t.Fatalf("OCR: %v", err)
	}
	if text.Model.GetId() != "ppocr" || text.Regions[0].Text != "EXIT" {
		t.Fatalf("OCR = %+v", text)
	}

	node.mu.Lock()
	defer node.mu.Unlock()
	for _, header := range node.headers {
		if header.GetContentType() != "image/webp" {
			t.Errorf("%s was sent as %q, want image/webp", header.GetContract(), header.GetContentType())
		}
	}
}

func TestLumenOfferingTaskMatchesTheSelector(t *testing.T) {
	species := &pb.Offering{Contract: homenative.ContractClassifyImage, Attributes: map[string]string{homenative.AttrClassifyDomain: "species"}}
	objects := &pb.Offering{Contract: homenative.ContractClassifyImage, Attributes: map[string]string{homenative.AttrClassifyDomain: "objects"}}
	if got := LumenOfferingTask(species); got != LumenTaskSpeciesClassify {
		t.Fatalf("species offering task = %q", got)
	}
	if got := LumenOfferingTask(objects); got != "" {
		t.Fatalf("object classifier offering task = %q, want none", got)
	}
	if got := LumenOfferingTask(&pb.Offering{Contract: homenative.ContractOpenAIEmbeddings}); got != "" {
		t.Fatalf("openai embeddings offering task = %q, want none", got)
	}
}
