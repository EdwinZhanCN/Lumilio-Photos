package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// TaskStats is one indexing task's coverage.
type TaskStats struct {
	Indexed, Queued, Total int64
}

// Stats is GET /api/v1/assets/indexing/stats (legacy: GetIndexingStats,
// search/indexing/service.go:255-312), in one snapshot.
type Stats struct {
	PhotoTotal, VideoTotal int64
	Semantic, BioCLIP      TaskStats
	OCR, Face              TaskStats
	VideoSemantic          TaskStats
	ReindexJobs            int64
}

// ReadStats reads the coverage of every task, in the Repository when it is not
// the zero id. All counts run in one snapshot, so a failed backlog count fails
// the request like the others (the old read logged it and reported 0,
// :676-703).
func ReadStats(repository id.ID) db.Read[Stats] {
	return func(q db.Query) (Stats, error) {
		var repo *string
		if !repository.IsZero() {
			s := repository.String()
			repo = &s
		}
		var s Stats
		photos, err := countPhotos(q, countPhotosParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count photo assets: %w", err)
		}
		videos, err := countVideos(q, countVideosParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count video assets: %w", err)
		}
		s.PhotoTotal, s.VideoTotal = photos.Total, videos.Total
		s.Semantic.Total, s.OCR.Total, s.Face.Total = photos.Total, photos.Total, photos.Total
		s.VideoSemantic.Total = videos.Total
		sem, err := countPhotosSemantic(q, countPhotosSemanticParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count semantic coverage: %w", err)
		}
		bio, err := countBioPhotos(q, countBioPhotosParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count bio album photos: %w", err)
		}
		bioDone, err := countBioPhotosPredicted(q, countBioPhotosPredictedParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count bioclip coverage: %w", err)
		}
		ocr, err := countPhotosOCR(q, countPhotosOCRParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count ocr coverage: %w", err)
		}
		face, err := countPhotosFace(q, countPhotosFaceParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count face coverage: %w", err)
		}
		frames, err := countVideosFrames(q, countVideosFramesParams{RepositoryID: repo})
		if err != nil {
			return Stats{}, fmt.Errorf("count video semantic coverage: %w", err)
		}
		s.Semantic.Indexed, s.BioCLIP.Total, s.BioCLIP.Indexed = sem.Total, bio.Total, bioDone.Total
		s.OCR.Indexed, s.Face.Indexed, s.VideoSemantic.Indexed = ocr.Total, face.Total, frames.Total
		pending, err := countPendingEnrich(q)
		if err != nil {
			return Stats{}, fmt.Errorf("count the enrich backlog: %w", err)
		}
		for _, t := range []*TaskStats{&s.Semantic, &s.BioCLIP, &s.OCR, &s.Face, &s.VideoSemantic} {
			t.Queued = pending.Total
		}
		if s.ReindexJobs, err = reindexRows.Pending()(q); err != nil {
			return Stats{}, fmt.Errorf("count pending rebuilds: %w", err)
		}
		return s, nil
	}
}
