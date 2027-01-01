package store

import (
	"fmt"
	"strconv"
	"time"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// Stats reads the photo statistics of the library, or of one Repository: the
// photos a statistic counts are the active Assets (of every type, as the old
// statements counted them), of the scope, in the Repository when one is given,
// with the instant they were taken or else uploaded (queries.sql).
type Stats struct{}

// FocalLength is how many photos were taken at one focal length.
type FocalLength struct {
	Length float64
	Count  int64
}

// CameraLens is how many photos one camera and lens took together.
type CameraLens struct {
	Camera, Lens string
	Count        int64
}

// TimeBucket counts the photos of one hour of the day or one month: Label is
// the hour ("14:00") or the month ("2026-05"), Value the hour or the month's
// start as Unix seconds.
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

// FocalLengths counts photos by focal length, the most used first, at most 50
// (legacy: GetFocalLengthDistribution).
func (Stats) FocalLengths(sc owner.Scope, repository *string) db.Read[[]FocalLength] {
	return func(q db.Query) ([]FocalLength, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []FocalLength{}, nil
		}
		rows, err := focalLengths(q, focalLengthsParams{RepositoryID: repository, OwnerID: who})
		if err != nil {
			return nil, fmt.Errorf("focal lengths: %w", err)
		}
		out := make([]FocalLength, 0, len(rows))
		for _, r := range rows {
			out = append(out, FocalLength{Length: r.FocalLength, Count: r.Count})
		}
		return out, nil
	}
}

// CameraLenses counts photos by camera and lens, the most used first, at most
// limit (legacy: GetCameraLensStats). A model SQLite does not give as TEXT (a
// number or boolean) is read as "", as the old service read it; a JSON array or
// object reads as its text.
func (Stats) CameraLenses(sc owner.Scope, repository *string, limit int64) db.Read[[]CameraLens] {
	return func(q db.Query) ([]CameraLens, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []CameraLens{}, nil
		}
		rows, err := cameraLenses(q, cameraLensesParams{RepositoryID: repository, OwnerID: who, Limit: limit})
		if err != nil {
			return nil, fmt.Errorf("camera lenses: %w", err)
		}
		out := make([]CameraLens, 0, len(rows))
		for _, r := range rows {
			out = append(out, CameraLens{Camera: textOnly(r.CameraModel, r.CameraType), Lens: textOnly(r.LensModel, r.LensType), Count: r.Count})
		}
		return out, nil
	}
}

// textOnly is a value as the old service's string assertion read it: its
// driver handed back a TEXT value as a Go string and any other as another type,
// so the value when its SQLite type is text, else "".
func textOnly(value, sqliteType string) string {
	if sqliteType != "text" {
		return ""
	}
	return value
}

// Hourly counts photos by hour of the day, UTC (legacy:
// GetTimeDistributionHourly).
func (Stats) Hourly(sc owner.Scope, repository *string) db.Read[[]TimeBucket] {
	return func(q db.Query) ([]TimeBucket, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []TimeBucket{}, nil
		}
		rows, err := hourly(q, hourlyParams{RepositoryID: repository, OwnerID: who})
		if err != nil {
			return nil, fmt.Errorf("hourly distribution: %w", err)
		}
		out := make([]TimeBucket, 0, len(rows))
		for _, r := range rows {
			hour := int(r.Hour)
			out = append(out, TimeBucket{Label: strconv.Itoa(hour) + ":00", Value: hour, Count: r.Count})
		}
		return out, nil
	}
}

// Monthly counts photos by month, the latest 24 months, newest first (legacy:
// GetTimeDistributionMonthly). A month the catalog gives in no readable form is
// skipped.
func (Stats) Monthly(sc owner.Scope, repository *string) db.Read[[]TimeBucket] {
	return func(q db.Query) ([]TimeBucket, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []TimeBucket{}, nil
		}
		rows, err := monthly(q, monthlyParams{RepositoryID: repository, OwnerID: who})
		if err != nil {
			return nil, fmt.Errorf("monthly distribution: %w", err)
		}
		out := make([]TimeBucket, 0, len(rows))
		for _, r := range rows {
			if r.Month == nil || *r.Month == "" {
				continue
			}
			t, err := time.Parse("2006-01", *r.Month)
			if err != nil {
				continue
			}
			out = append(out, TimeBucket{Label: *r.Month, Value: int(t.Unix()), Count: r.Count})
		}
		return out, nil
	}
}

// DailyActivity counts photos per day between start and end, both included
// (legacy: GetDailyActivityHeatmap).
func (Stats) DailyActivity(sc owner.Scope, repository *string, start, end time.Time) db.Read[[]DayActivity] {
	return func(q db.Query) ([]DayActivity, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []DayActivity{}, nil
		}
		rows, err := dailyActivity(q, dailyActivityParams{
			RepositoryID: repository, OwnerID: who, StartMicros: start.UTC().UnixMicro(), EndMicros: end.UTC().UnixMicro(),
		})
		if err != nil {
			return nil, fmt.Errorf("daily activity: %w", err)
		}
		out := make([]DayActivity, 0, len(rows))
		for _, r := range rows {
			if r.Date == nil || *r.Date == "" {
				continue
			}
			out = append(out, DayActivity{Date: *r.Date, Count: r.Count})
		}
		return out, nil
	}
}

// AvailableYears lists the years that have photos and how many, newest first
// (legacy: GetAvailableYears).
func (Stats) AvailableYears(sc owner.Scope, repository *string) db.Read[[]browse.YearCount] {
	return func(q db.Query) ([]browse.YearCount, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []browse.YearCount{}, nil
		}
		rows, err := availableYears(q, availableYearsParams{RepositoryID: repository, OwnerID: who})
		if err != nil {
			return nil, fmt.Errorf("available years: %w", err)
		}
		out := make([]browse.YearCount, 0, len(rows))
		for _, r := range rows {
			out = append(out, browse.YearCount{Year: int(r.Year), Count: r.Count})
		}
		return out, nil
	}
}
