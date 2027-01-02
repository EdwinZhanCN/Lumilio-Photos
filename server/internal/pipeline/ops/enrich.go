package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/species"
	"lumilio.dev/server/internal/work/states"
)

// MaxImageBytes bounds the derivative read for inference: a medium WebP of an
// image is far below it; a file above it is not one the stage wrote.
const MaxImageBytes = 64 << 20

// SpeciesTopK is how many species labels one classification asks for (legacy:
// runBioClip).
const SpeciesTopK = 3

// FaceCropVersion fences how a crop is cut and encoded (legacy:
// people/service.go faceCropVersion).
const FaceCropVersion = "1"

// ErrNotReady is a dependency the enrichment needs that the earlier stages
// have not made yet (the old ErrEnrichmentNotReady): the stage is retried, and
// the failure counts as the old one did.
var ErrNotReady = errors.New("asset enrichment dependency is not ready")

// enrich is the enrich_asset delivery: the optional enrichment of an Asset in
// the old order (legacy: queue/enrichment_runner.go Run), committed with the
// acknowledgement of the stage. Every part is optional; a part the switches
// of the ML settings turn off, or no connected node offers, is simply not in
// the result. When nothing that is turned on for the Asset is offered, it waits
// (errNoNode).
func (s *Service) enrich(dl wait.Deadline, r run) error {
	located, err := s.cfg.Catalog.Locate(s.cfg.Stamper, dl, r.Identity)
	if err != nil {
		return err
	}
	src := located.Value
	cfg, err := s.cfg.Catalog.ML(dl)
	if err != nil {
		return fmt.Errorf("load ML settings: %w", err)
	}
	e := compose.Enrichment{Identity: r.Identity}
	served := s.served(cfg)
	hold := holdOf(cfg, served)
	if src.Type == asset.Photo && hold.Photos || src.Type == asset.Video && hold.Videos {
		return errNoNode
	}
	cfg = served
	switch src.Type {
	case asset.Photo:
		if err := s.enrichPhoto(dl, r, src, located.Cutover, cfg, &e); err != nil {
			return err
		}
	case asset.Video:
		if cfg.SemanticEnabled && cfg.VideoSemanticEnabled {
			if err := s.enrichVideo(dl, r, src, located.Cutover, cfg, &e); err != nil {
				return err
			}
		}
	case asset.Audio:
	}
	return s.step(dl, r, states.StepEnrichPublish, states.MediaUnknown, func() error {
		// The rebuilds the apply saw ended are read at submit time, never
		// earlier: an end seen after the faces were computed still counts
		// (DESIGN 8.2, amendment 564).
		if e.Faces != nil {
			e.Faces.Ended = s.rebuildsEnded()
		}
		_, err := s.cfg.Catalog.Enriched(dl, e)
		return committed(err)
	})
}

// errPartSkipped is a dependency of an enrichment part that is of another
// identity (K5 of DESIGN 7.3: a derivative row of another content or version,
// or its Repository gone): the part has no result and the stage is
// acknowledged with the parts it has (legacy: enrichmentDependencyError,
// enrichment_runner.go:265-271, 462-469).
var errPartSkipped = errors.New("pipeline: an enrichment dependency is of another identity")

// part runs one step of the enrichment. A part whose dependency is K4 or K5
// stale has no result (ran false) and is no failure; any other error is the
// stage's.
func (s *Service) part(dl wait.Deadline, r run, step states.Step, media states.MediaType, fn func() error) (ran bool, err error) {
	err = s.step(dl, r, step, media, fn)
	if errors.Is(err, errPartSkipped) || sourceChanged(err) {
		return false, nil
	}
	return err == nil, err
}

// enrichPhoto is the photo half of the runner, in the old order and on the
// demands of the old catalogue (legacy: pipeline_runtime.go:140-153): the
// perceptual hash, then the semantic embedding and its aesthetic score, the
// species predictions, the OCR and the faces (the semantic demand), and the
// zero-shot tags (the OCR demand).
func (s *Service) enrichPhoto(dl wait.Deadline, r run, src compose.Located, cutover repofs.Cutover, cfg settings.ML, e *compose.Enrichment) error {
	var vec []float32
	ran, err := s.part(dl, r, states.StepEnrichComputePHash, states.MediaPhoto, func() error {
		small, err := s.derivative(dl, r, pipeline.Small)
		if err != nil {
			return err
		}
		vec, err = PerceptualHash(small)
		return err
	})
	if err != nil {
		return err
	}
	if ran {
		e.PHash = &compose.Embedding{Type: search.EmbeddingPHash, Model: PHashModel, Vector: vec, Primary: true}
	}
	var medium []byte
	var image lumen.EncodedImage
	load := func() error {
		if medium != nil {
			return nil
		}
		data, err := s.derivative(dl, r, pipeline.Medium)
		if err != nil {
			return err
		}
		if image, err = lumen.NewEncodedImage(data, "image/webp"); err != nil {
			return err
		}
		medium = data
		return nil
	}
	var semantic *lumen.Embedding
	if cfg.SemanticEnabled {
		var emb lumen.Embedding
		ran, err := s.part(dl, r, states.StepEnrichComputeSemantic, states.MediaPhoto, func() error {
			if err := load(); err != nil {
				return err
			}
			var err error
			emb, err = s.cfg.Lumen.EmbedImage(dl, image, "")
			if err != nil {
				return s.unserved(lumen.TaskSemanticImageEmbed, fmt.Errorf("generate semantic embedding: %w", err))
			}
			if len(emb.Vector) == 0 {
				return errors.New("semantic embedding is empty")
			}
			return nil
		})
		if err != nil {
			return err
		}
		if ran {
			semantic = &emb
			e.Semantic = &compose.Embedding{Type: search.EmbeddingSemantic, Model: emb.Space, Vector: emb.Vector, Primary: true}
			if score, ok := emb.AestheticScore(); ok {
				e.Aesthetic = &compose.Aesthetic{Score: score, Model: emb.Model.ID}
			}
		}
	}
	// BioCLIP is scoped to bio albums: the membership is read at the old place
	// (DESIGN 6.3, amendment 459); an Asset outside every bio album clears its
	// predictions, one inside with BioCLIP off has no species part.
	inBio, err := s.cfg.Catalog.InBioAlbum(dl, r.Identity)
	if err != nil {
		return fmt.Errorf("check asset bio album membership: %w", err)
	}
	switch {
	case inBio && cfg.BioCLIPEnabled:
		var preds []species.Prediction
		ran, err := s.part(dl, r, states.StepEnrichComputeBioClip, states.MediaPhoto, func() error {
			if err := load(); err != nil {
				return err
			}
			c, err := s.cfg.Lumen.ClassifySpecies(dl, image, SpeciesTopK)
			if err != nil {
				return s.unserved(lumen.TaskSpeciesClassify, fmt.Errorf("classify species: %w", err))
			}
			preds = make([]species.Prediction, 0, len(c.Labels))
			for _, l := range c.Labels {
				preds = append(preds, species.Prediction{Label: l.Label, Score: l.Score})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !ran {
			// K4/K5: the old runner skipped the part and still wrote an empty,
			// non-nil species result, which clears the predictions (legacy:
			// enrichment_runner.go:164-174, species/apply_predictions.go:20-25).
			preds = []species.Prediction{}
		}
		e.Species = &preds
	case !inBio:
		none := []species.Prediction{}
		e.Species = &none
	}
	if cfg.OCREnabled {
		var o *compose.OCR
		ran, err := s.part(dl, r, states.StepEnrichComputeSemantic, states.MediaPhoto, func() error {
			if err := load(); err != nil {
				return err
			}
			regions, err := s.cfg.Lumen.OCR(dl, image)
			if err != nil {
				return s.unserved(lumen.TaskOCR, fmt.Errorf("run OCR: %w", err))
			}
			o = &compose.OCR{Model: regions.Model.ID}
			for _, t := range regions.Regions {
				o.Regions = append(o.Regions, search.Region{Text: t.Text, Confidence: t.Confidence, Polygon: t.Polygon})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if ran {
			e.OCR = o
		}
	}
	if cfg.FaceEnabled {
		var res *peoplestore.FaceResult
		ran, err := s.part(dl, r, states.StepEnrichComputeSemantic, states.MediaPhoto, func() error {
			if err := load(); err != nil {
				return err
			}
			var err error
			res, err = s.faces(dl, src, cutover, image, medium)
			return err
		})
		if err != nil {
			return err
		}
		if ran {
			e.Faces = res
		}
	}
	// Zero-shot classification consumes the semantic embedding, so it follows
	// the semantic step (legacy: runZeroShot); a build without the classifier
	// leaves the Asset's tags as they were.
	if cls := s.zeroShot(); cfg.SemanticEnabled && semantic != nil && cls != nil {
		var tags []search.AITag
		ran, err := s.part(dl, r, states.StepEnrichComputeOCR, states.MediaPhoto, func() error {
			var err error
			tags, err = cls.Classify(dl, semantic.Vector, semantic.Space)
			if err != nil {
				return fmt.Errorf("classify asset: %w", err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if ran {
			if tags == nil {
				tags = []search.AITag{}
			}
			e.Tags = &tags
		}
	}
	return nil
}

// derivative reads the artifact the derivatives stage published at a size.
// One that has not been published is the old ErrEnrichmentNotReady; one of
// another identity, or of a Repository that is gone, is errPartSkipped (K5).
func (s *Service) derivative(dl wait.Deadline, r run, size pipeline.ThumbnailSize) ([]byte, error) {
	derived, err := s.cfg.Catalog.Thumbnail(s.cfg.Stamper, dl, r.Identity, size)
	d := derived.Value
	if errors.Is(err, compose.ErrNotReady) {
		return nil, fmt.Errorf("%w: %s thumbnail", ErrNotReady, size)
	}
	if errors.Is(err, compose.ErrStale) {
		return nil, errPartSkipped
	}
	if err != nil {
		return nil, err
	}
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: d.Thumbnail.Fence.String(), Stage: derivativesDir,
		PipelineVersion: d.Thumbnail.Version, Name: d.Thumbnail.Name})
	if err != nil {
		return nil, err
	}
	data, err := s.cfg.Reads.ReadAll(handle(d.Repository, derived.Cutover), p, MaxImageBytes)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s thumbnail", ErrNotReady, size)
		}
		return nil, fmt.Errorf("open %s thumbnail: %w", size, err)
	}
	return data, nil
}

// faces recognizes the faces of the image and publishes a crop for each, outside
// any transaction: a crop whose result never commits is an unreferenced artifact
// the cleaner reclaims (legacy: runFace, PublishFaceCrops). cutover is that of
// the access.View that read src.
func (s *Service) faces(dl wait.Deadline, src compose.Located, cutover repofs.Cutover, img lumen.EncodedImage, encoded []byte) (*peoplestore.FaceResult, error) {
	if len(src.Places) == 0 {
		return nil, errStale
	}
	if s.cfg.Imaging == nil {
		return nil, fmt.Errorf("%w: no imaging", errUnconfigured)
	}
	repo := handle(src.Places[0].Repository, cutover)
	started := s.cfg.Clock.Now()
	res, err := s.cfg.Lumen.RecognizeFaces(dl, img)
	if err != nil {
		return nil, s.unserved(lumen.TaskFaceRecognition, fmt.Errorf("run face recognition: %w", err))
	}
	// FaceResult.Ended is filled in the publish step (enrich), at submit time.
	out := &peoplestore.FaceResult{Model: res.Model.ID, Space: res.Space, Repository: repo.ID}
	for i, f := range res.Faces {
		box := people.Box{X1: f.Box.X, Y1: f.Box.Y, X2: f.Box.X + f.Box.Width, Y2: f.Box.Y + f.Box.Height}
		if f.Box.Width <= 0 || f.Box.Height <= 0 || !box.Valid() {
			return nil, fmt.Errorf("face %d: invalid bounding box %+v", i, f.Box)
		}
		data, err := s.cfg.Imaging.Crop(encoded, box)
		if err != nil {
			return nil, fmt.Errorf("face %d: %w", i, err)
		}
		sum := sha256.Sum256([]byte(box.JSON()))
		name := fmt.Sprintf("%d-%s.webp", i, hex.EncodeToString(sum[:6]))
		art := repofs.ArtifactID{SourceFence: src.Content.String(), Stage: "faces", PipelineVersion: FaceCropVersion, Name: name}
		if _, err := s.cfg.Artifacts.Publish(repo, art, data); err != nil {
			return nil, fmt.Errorf("publish face crop %d: %w", i, err)
		}
		var points []float32
		for _, p := range f.Landmarks {
			points = append(points, p[0], p[1])
		}
		out.Faces = append(out.Faces, peoplestore.NewFace{
			Box: box, Confidence: float64(f.Confidence), Embedding: db.Vector(f.Embedding), Landmarks: points,
			Crop: people.Crop{Fence: art.SourceFence, Version: art.PipelineVersion, Name: name},
		})
	}
	out.ProcessingMS = s.cfg.Clock.Now().Sub(started).Milliseconds()
	return out, nil
}

// enrichVideo samples frames of the web version of a video and embeds each; the
// embedding space of the first pins the rest, so one video never mixes spaces
// (legacy: ProcessVideoFramesTask). A catalog with no duration for the video
// has the web version probed for it (video_frames_task.go:125-134).
func (s *Service) enrichVideo(dl wait.Deadline, r run, src compose.Located, cutover repofs.Cutover, cfg settings.ML, e *compose.Enrichment) error {
	if len(src.Places) == 0 {
		return errStale
	}
	repo := handle(src.Places[0].Repository, cutover)
	web, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: r.Fence.String(), Stage: transcodeDir, PipelineVersion: r.Version, Name: webVideo})
	if err != nil {
		return err
	}
	var frames []search.Frame
	var model string
	ran, err := s.part(dl, r, states.StepEnrichComputeSemantic, states.MediaVideo, func() error {
		var duration float64
		if src.Duration != nil && *src.Duration > 0 {
			duration = *src.Duration
		} else {
			info, err := s.probeWeb(dl, repo, web)
			if err != nil {
				return fmt.Errorf("probe web video duration: %w", err)
			}
			duration = info.Duration
		}
		timestamps, err := s.timestamps(dl, repo, web, duration, cfg)
		if err != nil {
			return err
		}
		for _, ms := range timestamps {
			jpeg, err := s.frameAt(dl, repo, web, ms)
			if err != nil {
				return fmt.Errorf("extract frame at %dms: %w", ms, err)
			}
			img, err := lumen.NewEncodedImage(jpeg, "image/jpeg")
			if err != nil {
				return fmt.Errorf("read frame at %dms: %w", ms, err)
			}
			emb, err := s.cfg.Lumen.EmbedImage(dl, img, model)
			if err != nil {
				return s.unserved(lumen.TaskSemanticImageEmbed, fmt.Errorf("embed frame at %dms: %w", ms, err))
			}
			if len(emb.Vector) == 0 {
				return fmt.Errorf("empty embedding for frame at %dms", ms)
			}
			if model == "" {
				model = emb.Space
			}
			frames = append(frames, search.Frame{TsMs: ms, Vector: emb.Vector})
		}
		return nil
	})
	if err != nil || !ran {
		return err
	}
	if len(frames) == 0 {
		return errors.New("no semantic frames extracted")
	}
	e.Frames = &compose.Frames{Model: model, Frames: frames}
	return nil
}

// notReady is a web version the transcode has not published: the old
// ErrVideoFramesNotReady.
func notReady(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: web video: %w", ErrNotReady, err)
	}
	return err
}

// probeWeb runs ffprobe on the pinned web version.
func (s *Service) probeWeb(dl wait.Deadline, repo repofs.Repo, p repofs.Path) (info ffmpeg.VideoInfo, err error) {
	info, err = s.probeVideo(dl, repo, p)
	return info, notReady(err)
}

// timestamps are the frames of a video of that duration: the middle one, evenly
// spaced ones, or its scene cuts (ffmpeg.SceneCuts on the pinned web version,
// whose failure the old server answered with the even frames too).
func (s *Service) timestamps(dl wait.Deadline, repo repofs.Repo, web repofs.Path, duration float64, cfg settings.ML) ([]int32, error) {
	maxN, long := cfg.EffectiveVideoMaxFrames(), cfg.EffectiveVideoLongThresholdSeconds()
	var cuts []int32
	if ChooseStrategy(duration, long) == StrategyScene {
		tools, err := s.tools()
		if err != nil {
			return nil, err
		}
		threshold := cfg.EffectiveVideoSceneThreshold()
		err = s.cfg.Reads.WithPinned(repo, web, func(abs string) error {
			var err error
			cuts, err = ffmpeg.SceneCuts(dl, tools, abs, threshold, duration)
			return err
		})
		if err != nil {
			if dl.Err() != nil {
				return nil, err
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil, notReady(err)
			}
			cuts = nil
		}
	}
	return Timestamps(duration, maxN, long, cuts), nil
}

// frameAt is one JPEG frame of the file at the artifact path, at ms: the old
// semantic frame (no hardware acceleration and no scaling; legacy:
// video_semantic_frames.go:160-176).
func (s *Service) frameAt(dl wait.Deadline, repo repofs.Repo, p repofs.Path, ms int32) ([]byte, error) {
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	var frame []byte
	err = s.cfg.Scratch.With(".jpg", func(f hostfs.File) error {
		out := f.Path()
		if err := s.cfg.Reads.WithPinned(repo, p, func(abs string) error {
			return ffmpeg.SemanticFrame(dl, tools, abs, out, ms)
		}); err != nil {
			return notReady(err)
		}
		var err error
		frame, err = f.ReadAll(MaxImageBytes)
		return err
	})
	if err == nil && len(frame) == 0 {
		err = errors.New("extracted frame is empty")
	}
	return frame, err
}
