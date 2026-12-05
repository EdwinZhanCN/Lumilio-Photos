package assets

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
)

// FocalLengthOutput is the focal length distribution.
type FocalLengthOutput struct {
	Body FocalLengthDistributionResponse
}

// CameraLensInput limits the camera and lens combinations.
type CameraLensInput struct {
	Limit int32 `query:"limit" default:"20" minimum:"1" doc:"Number of results to return"`
	RepositoryScope
}

// CameraLensOutput is the most used camera and lens combinations.
type CameraLensOutput struct {
	Body CameraLensStatsResponse
}

// TimeDistributionInput chooses hourly or monthly buckets.
type TimeDistributionInput struct {
	Type string `query:"type" default:"hourly" enum:"hourly,monthly" doc:"Distribution type: hourly or monthly"`
	RepositoryScope
}

// TimeDistributionOutput is the shooting time distribution.
type TimeDistributionOutput struct {
	Body TimeDistributionResponse
}

// DailyActivityInput chooses the heatmap's days: a calendar year, an
// inclusive date range, or the last days; the current year by default.
type DailyActivityInput struct {
	Year      int    `query:"year" minimum:"1900" maximum:"2200" doc:"Calendar year (e.g. 2024)"`
	StartDate string `query:"start_date" doc:"Start date in YYYY-MM-DD (must be used with end_date)"`
	EndDate   string `query:"end_date" doc:"End date in YYYY-MM-DD, inclusive (must be used with start_date)"`
	Days      int    `query:"days" minimum:"1" maximum:"36500" doc:"Deprecated fallback: number of days to look back (used only when year/start_date/end_date are absent)"`
	RepositoryScope
}

// HeatmapOutput is the daily activity.
type HeatmapOutput struct {
	Body HeatmapResponse
}

// AvailableYearsOutput is the years with photos.
type AvailableYearsOutput struct {
	Body AvailableYearsResponse
}

func registerStats(api huma.API, deps Deps) {
	// Library statistics are not owner-scoped.
	guards := []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}
	problems := []httpx.Problem{
		documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
		documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
	}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/focal-length",
		Summary:     "Get focal length distribution",
		Description: "Get distribution of commonly used focal lengths",
		Tags:        []string{"stats"},
		Guards:      guards,
		Problems:    problems,
	}, func(ctx context.Context, input *RepositoryScope) (*FocalLengthOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		counts, err := deps.Stats.FocalLengths(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		response := FocalLengthDistributionResponse{Data: make([]FocalLengthBucket, 0, len(counts))}
		for _, count := range counts {
			response.Data = append(response.Data, FocalLengthBucket{FocalLength: count.FocalLength, Count: count.Count})
			response.Total += count.Count
		}
		return &FocalLengthOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/camera-lens",
		Summary:     "Get camera lens combination stats",
		Description: "Get top N camera+lens combinations",
		Tags:        []string{"stats"},
		Guards:      guards,
		Problems:    problems,
	}, func(ctx context.Context, input *CameraLensInput) (*CameraLensOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		counts, err := deps.Stats.CameraLenses(ctx, repositoryID, int64(input.Limit))
		if err != nil {
			return nil, err
		}
		response := CameraLensStatsResponse{Data: make([]CameraLensCombination, 0, len(counts))}
		for _, count := range counts {
			response.Data = append(response.Data, CameraLensCombination{CameraModel: count.CameraModel, LensModel: count.LensModel, Count: count.Count})
			response.Total += count.Count
		}
		return &CameraLensOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/time-distribution",
		Summary:     "Get time distribution",
		Description: "Get shooting time distribution by hour or month",
		Tags:        []string{"stats"},
		Guards:      guards,
		Problems:    problems,
	}, func(ctx context.Context, input *TimeDistributionInput) (*TimeDistributionOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		read := deps.Stats.Hourly
		if input.Type == "monthly" {
			read = deps.Stats.Monthly
		}
		buckets, err := read(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		data := make([]TimeBucket, 0, len(buckets))
		for _, bucket := range buckets {
			data = append(data, TimeBucket{Label: bucket.Label, Value: bucket.Value, Count: bucket.Count})
		}
		return &TimeDistributionOutput{Body: TimeDistributionResponse{Data: data, Type: input.Type}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/daily-activity",
		Summary:     "Get daily activity heatmap",
		Description: "Get daily shooting activity heatmap data for a calendar year or custom date range.",
		Tags:        []string{"stats"},
		Guards:      guards,
		Problems:    problems,
	}, func(ctx context.Context, input *DailyActivityInput) (*HeatmapOutput, error) {
		start, end, err := heatmapRange(input, time.Now())
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		days, err := deps.Stats.DailyActivity(ctx, repositoryID, start, end)
		if err != nil {
			return nil, err
		}
		data := make([]HeatmapValue, 0, len(days))
		for _, day := range days {
			data = append(data, HeatmapValue{Date: day.Date, Count: day.Count})
		}
		return &HeatmapOutput{Body: HeatmapResponse{Data: data}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/stats/available-years",
		Summary:     "Get available years",
		Description: "Get list of years that have photo data",
		Tags:        []string{"stats"},
		Guards:      guards,
		Problems:    problems,
	}, func(ctx context.Context, input *RepositoryScope) (*AvailableYearsOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		years, err := deps.Stats.AvailableYears(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		return &AvailableYearsOutput{Body: AvailableYearsResponse{Years: years}}, nil
	})
}

const heatmapDateLayout = "2006-01-02"

// heatmapRange resolves the heatmap's days in now's location. A year wins,
// then a date range, then the deprecated days; Huma has checked the year
// and days bounds, and zero means absent.
func heatmapRange(input *DailyActivityInput, now time.Time) (time.Time, time.Time, error) {
	location := now.Location()
	startRaw := strings.TrimSpace(input.StartDate)
	endRaw := strings.TrimSpace(input.EndDate)
	if input.Year != 0 {
		if startRaw != "" || endRaw != "" {
			return time.Time{}, time.Time{}, errors.New("year cannot be combined with start_date/end_date")
		}
		return calendarYear(input.Year, location)
	}
	if startRaw != "" || endRaw != "" {
		if startRaw == "" || endRaw == "" {
			return time.Time{}, time.Time{}, errors.New("start_date and end_date must be provided together")
		}
		start, err := time.ParseInLocation(heatmapDateLayout, startRaw, location)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("invalid start_date format. Expected YYYY-MM-DD")
		}
		end, err := time.ParseInLocation(heatmapDateLayout, endRaw, location)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("invalid end_date format. Expected YYYY-MM-DD")
		}
		if end.Before(start) {
			return time.Time{}, time.Time{}, errors.New("end_date must be on or after start_date")
		}
		return start, end.AddDate(0, 0, 1).Add(-time.Nanosecond), nil
	}
	if input.Days != 0 {
		return now.AddDate(0, 0, -input.Days), now, nil
	}
	return calendarYear(now.Year(), location)
}

func calendarYear(year int, location *time.Location) (time.Time, time.Time, error) {
	start := time.Date(year, time.January, 1, 0, 0, 0, 0, location)
	end := time.Date(year+1, time.January, 1, 0, 0, 0, 0, location).Add(-time.Nanosecond)
	return start, end, nil
}
