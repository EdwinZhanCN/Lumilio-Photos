package stats

import (
	"context"
	"strconv"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// Queries are the catalog reads behind the photo statistics.
type Queries interface {
	GetFocalLengthDistribution(ctx context.Context, repositoryID interface{}) ([]repo.GetFocalLengthDistributionRow, error)
	GetCameraLensStats(ctx context.Context, arg repo.GetCameraLensStatsParams) ([]repo.GetCameraLensStatsRow, error)
	GetTimeDistributionHourly(ctx context.Context, repositoryID interface{}) ([]repo.GetTimeDistributionHourlyRow, error)
	GetTimeDistributionMonthly(ctx context.Context, repositoryID interface{}) ([]repo.GetTimeDistributionMonthlyRow, error)
	GetDailyActivityHeatmap(ctx context.Context, arg repo.GetDailyActivityHeatmapParams) ([]repo.GetDailyActivityHeatmapRow, error)
	GetAvailableYears(ctx context.Context, repositoryID interface{}) ([]int64, error)
}

// Reader reads the photo statistics of the library, or of one repository
// when a repository ID is valid: focal lengths, camera and lens
// combinations, capture times, daily activity, and the years with photos.
type Reader struct {
	queries Queries
}

// New builds the statistics reader over queries.
func New(queries Queries) *Reader {
	return &Reader{queries: queries}
}

// FocalLengthCount is how many photos were taken at one focal length.
type FocalLengthCount struct {
	FocalLength float64
	Count       int64
}

// CameraLensCount is how many photos one camera and lens took together.
type CameraLensCount struct {
	CameraModel string
	LensModel   string
	Count       int64
}

// TimeBucket counts the photos taken in one hour of the day or one month.
// Value is the hour, or the month's start as Unix seconds.
type TimeBucket struct {
	Label string
	Value int
	Count int64
}

// DayActivity counts the photos taken on one day (YYYY-MM-DD).
type DayActivity struct {
	Date  string
	Count int64
}

func (s *Reader) FocalLengths(ctx context.Context, repositoryID uuid.NullUUID) ([]FocalLengthCount, error) {
	rows, err := s.queries.GetFocalLengthDistribution(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	counts := make([]FocalLengthCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, FocalLengthCount{FocalLength: numericValue(row.FocalLength), Count: row.Count})
	}
	return counts, nil
}

// CameraLenses returns the limit most used camera and lens combinations.
func (s *Reader) CameraLenses(ctx context.Context, repositoryID uuid.NullUUID, limit int64) ([]CameraLensCount, error) {
	rows, err := s.queries.GetCameraLensStats(ctx, repo.GetCameraLensStatsParams{RepositoryID: repositoryID, Limit: limit})
	if err != nil {
		return nil, err
	}
	counts := make([]CameraLensCount, 0, len(rows))
	for _, row := range rows {
		camera, _ := row.CameraModel.(string)
		lens, _ := row.LensModel.(string)
		counts = append(counts, CameraLensCount{CameraModel: camera, LensModel: lens, Count: row.Count})
	}
	return counts, nil
}

// Hourly counts photos by hour of the day.
func (s *Reader) Hourly(ctx context.Context, repositoryID uuid.NullUUID) ([]TimeBucket, error) {
	rows, err := s.queries.GetTimeDistributionHourly(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	buckets := make([]TimeBucket, 0, len(rows))
	for _, row := range rows {
		buckets = append(buckets, TimeBucket{Label: strconv.Itoa(int(row.Hour)) + ":00", Value: int(row.Hour), Count: row.Count})
	}
	return buckets, nil
}

// Monthly counts photos by month; a month the catalog cannot read is
// skipped.
func (s *Reader) Monthly(ctx context.Context, repositoryID uuid.NullUUID) ([]TimeBucket, error) {
	rows, err := s.queries.GetTimeDistributionMonthly(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	buckets := make([]TimeBucket, 0, len(rows))
	for _, row := range rows {
		label := stringValue(row.Month)
		if label == "" {
			continue
		}
		month, err := time.Parse("2006-01", label)
		if err != nil {
			continue
		}
		buckets = append(buckets, TimeBucket{Label: label, Value: int(month.Unix()), Count: row.Count})
	}
	return buckets, nil
}

// DailyActivity counts photos per day between start and end.
func (s *Reader) DailyActivity(ctx context.Context, repositoryID uuid.NullUUID, start, end time.Time) ([]DayActivity, error) {
	rows, err := s.queries.GetDailyActivityHeatmap(ctx, repo.GetDailyActivityHeatmapParams{
		RepositoryID: repositoryID,
		StartTime:    dbtypes.NewTimestamp(start),
		EndTime:      dbtypes.NewTimestamp(end),
	})
	if err != nil {
		return nil, err
	}
	days := make([]DayActivity, 0, len(rows))
	for _, row := range rows {
		if date := stringValue(row.Date); date != "" {
			days = append(days, DayActivity{Date: date, Count: row.Count})
		}
	}
	return days, nil
}

// AvailableYears lists the years that have photos.
func (s *Reader) AvailableYears(ctx context.Context, repositoryID uuid.NullUUID) ([]int, error) {
	rows, err := s.queries.GetAvailableYears(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	years := make([]int, 0, len(rows))
	for _, year := range rows {
		years = append(years, int(year))
	}
	return years, nil
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return ""
	}
}

func numericValue(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	case string:
		parsed, _ := strconv.ParseFloat(typed, 64)
		return parsed
	case []byte:
		parsed, _ := strconv.ParseFloat(string(typed), 64)
		return parsed
	default:
		return 0
	}
}
