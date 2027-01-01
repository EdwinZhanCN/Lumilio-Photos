package ops

import (
	"time"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// FocalLengths answers GET /api/v1/stats/focal-length.
func (s *Service) FocalLengths(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error) {
	return s.cfg.Catalog.FocalLengths(r, dl, sc, repository)
}

// CameraLenses answers GET /api/v1/stats/camera-lens: the limit most used
// camera and lens pairs.
func (s *Service) CameraLenses(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error) {
	return s.cfg.Catalog.CameraLenses(r, dl, sc, repository, limit)
}

// TimeDistribution answers GET /api/v1/stats/time-distribution: by month when
// monthly, else by hour.
func (s *Service) TimeDistribution(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, monthly bool) ([]store.TimeBucket, error) {
	if monthly {
		return s.cfg.Catalog.Monthly(r, dl, sc, repository)
	}
	return s.cfg.Catalog.Hourly(r, dl, sc, repository)
}

// DailyActivity answers GET /api/v1/stats/daily-activity: the days the request
// names (a refusal of them is checked before the Repository is read), counted.
func (s *Service) DailyActivity(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, in browse.HeatmapInput, repository string, now time.Time) ([]store.DayActivity, error) {
	start, end, err := browse.HeatmapRange(in, now)
	if err != nil {
		return nil, refuse(err)
	}
	repo, err := Repository(repository)
	if err != nil {
		return nil, err
	}
	return s.cfg.Catalog.DailyActivity(r, dl, sc, repo, start, end)
}

// AvailableYears answers GET /api/v1/stats/available-years.
func (s *Service) AvailableYears(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error) {
	return s.cfg.Catalog.AvailableYears(r, dl, sc, repository)
}
