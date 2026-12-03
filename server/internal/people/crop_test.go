package people

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/media/imaging"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/layout"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

func TestFaceCropUsesDisplayCoordinates(t *testing.T) {
	imaging.StartVips()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 80, 40)), nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	segment := append([]byte{0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	src := append(append(append([]byte{}, b.Bytes()[:2]...), segment...), b.Bytes()[2:]...)
	// This face exists in the lower half of the displayed portrait, outside
	// the unrotated landscape's height. No crop can succeed before orientation.
	out, err := encodeFaceCrop(src, &FaceBoundingBox{X1: 10, Y1: 55, X2: 30, Y2: 75})
	if err != nil {
		t.Fatal(err)
	}
	crop, err := vips.NewImageFromBuffer(out)
	if err != nil {
		t.Fatal(err)
	}
	defer crop.Close()
	if _, err := crop.ToGoImage(); err != nil {
		t.Fatal(err)
	}
	if crop.Width() <= 0 || crop.Height() <= 0 || crop.Height() > 80 {
		t.Fatal("invalid crop size")
	}
	for _, bbox := range []*FaceBoundingBox{nil, {X1: float32(math.NaN()), Y1: 0, X2: 10, Y2: 10}, {X1: 5, Y1: 5, X2: 4, Y2: 10}, {X1: 200, Y1: 200, X2: 210, Y2: 210}} {
		if _, err := encodeFaceCrop(src, bbox); err == nil {
			t.Fatalf("invalid bounds accepted: %+v", bbox)
		}
	}
}

// Crops are published before the catalog transaction as immutable faces
// artifacts of the content, one per face in order, and republishing the same
// result adopts the same files.
func TestPublishFaceCropsWritesFacesArtifacts(t *testing.T) {
	imaging.StartVips()
	var source bytes.Buffer
	if err := jpeg.Encode(&source, image.NewRGBA(image.Rect(0, 0, 80, 60)), nil); err != nil {
		t.Fatal(err)
	}
	repositoryPath := t.TempDir()
	if err := layout.Init(repositoryPath); err != nil {
		t.Fatal(err)
	}
	repository := repo.Repository{RepoID: uuid.New(), Path: repositoryPath, Reachability: storagestate.RepositoryReachabilityActive}
	marker := repocfg.NewRepositoryConfig("Faces")
	marker.ID = repository.RepoID.String()
	if err := marker.SaveConfigToFile(repositoryPath); err != nil {
		t.Fatal(err)
	}
	files := storage.NewRepositoryFSFactory(nil, nil)
	open := func(ctx context.Context) (*storage.RepositoryFS, error) { return files.OpenContext(ctx, repository) }
	contentID := uuid.New()
	result := &homenative.Faces{Faces: []homenative.Face{{Box: homenative.Box{X: 5, Y: 5, Width: 20, Height: 20}}, {Box: homenative.Box{X: 40, Y: 10, Width: 30, Height: 40}}}}

	crops, err := PublishFaceCrops(context.Background(), repository.RepoID, open, contentID, result, source.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if crops.RepositoryID != repository.RepoID || len(crops.Artifacts) != 2 {
		t.Fatalf("crops = %+v", crops)
	}
	for index, identity := range crops.Artifacts {
		if identity.SourceFence != contentID.String() || identity.Stage != artifact.StageFaces || identity.PipelineVersion != faceCropVersion || !strings.HasPrefix(identity.Name, strconv.Itoa(index)+"-") {
			t.Fatalf("crop %d identity = %+v", index, identity)
		}
		stored, err := identity.Path()
		if err != nil {
			t.Fatal(err)
		}
		local, err := stored.Local()
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(filepath.Join(repositoryPath, local)); err != nil || info.Size() == 0 {
			t.Fatalf("crop %d on disk: %v", index, err)
		}
	}
	again, err := PublishFaceCrops(context.Background(), repository.RepoID, open, contentID, result, source.Bytes())
	if err != nil || !slices.Equal(again.Artifacts, crops.Artifacts) {
		t.Fatalf("republished crops = %+v, %v", again, err)
	}
	if _, err := PublishFaceCrops(context.Background(), uuid.New(), open, contentID, result, source.Bytes()); err == nil {
		t.Fatal("crops published in a repository other than the one named")
	}
}

// A result without faces publishes nothing and opens no repository, so an
// unreachable repository does not fail it.
func TestPublishFaceCropsWithoutFacesOpensNoRepository(t *testing.T) {
	repositoryID := uuid.New()
	open := func(context.Context) (*storage.RepositoryFS, error) {
		t.Fatal("opened the repository for a result without faces")
		return nil, nil
	}
	crops, err := PublishFaceCrops(context.Background(), repositoryID, open, uuid.New(), &homenative.Faces{}, nil)
	if err != nil || crops.RepositoryID != repositoryID || crops.Artifacts == nil || len(crops.Artifacts) != 0 {
		t.Fatalf("crops = %+v, %v", crops, err)
	}
}
