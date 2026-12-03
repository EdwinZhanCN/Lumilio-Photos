package assets

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"server/internal/catalog"
)

// TimelineBucket describes one calendar month in a browse timeline together
// with the 0-based list offset of its first visible row.
type TimelineBucket struct {
	Month  string
	Count  int
	Offset int
}

// TimelineResult holds monthly buckets ordered newest-first and the total
// visible row count matching the query.
type TimelineResult struct {
	Buckets      []TimelineBucket
	TotalVisible int
}

// QueryTimelineBuckets computes monthly counts and exact browse-list offsets
// for the current browse filter, sort order, stack mode, and viewer timezone.
func (s *assetService) QueryTimelineBuckets(ctx context.Context, params QueryAssetsParams) (TimelineResult, error) {
	var err error
	params, err = s.applyEventScope(ctx, params)
	if err != nil {
		return TimelineResult{}, err
	}
	params, err = s.applyPlaceScope(ctx, params)
	if err != nil {
		return TimelineResult{}, err
	}
	params.StackMode = normalizeStackMode(params.StackMode)
	if err := validateBrowseFilter(params); err != nil {
		return TimelineResult{}, err
	}
	if s.reader == nil {
		return TimelineResult{Buckets: []TimelineBucket{}}, nil
	}

	in, err := newUnifiedQueryInputs(params)
	if err != nil {
		return TimelineResult{}, err
	}

	rows, err := catalog.QueryTimelineTimestamps(ctx, s.reader, catalog.TimelineFilterParams{
		AssetIDs:         in.assetIDs,
		AssetTypes:       in.assetTypes,
		TagNames:         in.tagNames,
		StackKinds:       in.stackKinds,
		LifecycleState:   in.lifecycleState,
		Query:            in.query,
		AssetType:        params.AssetType,
		OwnerID:          params.OwnerID,
		RepositoryID:     in.repoUUID,
		FolderPath:       params.FolderPath,
		FolderRecursive:  params.FolderRecursive,
		PersonID:         params.PersonID,
		AlbumID:          params.AlbumID,
		TagName:          params.TagName,
		TagSource:        params.TagSource,
		FilenameVal:      params.FilenameValue,
		FilenameOperator: params.FilenameOperator,
		DateFrom:         in.dateFrom,
		DateTo:           in.dateTo,
		Composition:      in.composition,
		StackMembership:  in.stackMembership,
		Rating:           in.rating,
		Liked:            params.Liked,
		CameraModel:      params.CameraModel,
		LensModel:        params.LensModel,
		LocationNorth:    params.LocationNorth,
		LocationSouth:    params.LocationSouth,
		LocationEast:     params.LocationEast,
		LocationWest:     params.LocationWest,
		SortBy:           in.sortBy,
	}, params.StackMode == StackModeExpanded)
	if err != nil {
		return TimelineResult{}, fmt.Errorf("query timeline timestamps: %w", err)
	}

	return bucketTimelineTimestamps(rows, params.SortBy, params.ViewerTimeZone), nil
}

func bucketTimelineTimestamps(rows []catalog.TimelineTimestampRow, sortBy, viewerTimeZone string) TimelineResult {
	if len(rows) == 0 {
		return TimelineResult{Buckets: []TimelineBucket{}}
	}
	location := time.UTC
	if trimmed := strings.TrimSpace(viewerTimeZone); trimmed != "" {
		if loaded, err := time.LoadLocation(trimmed); err == nil {
			location = loaded
		}
	}
	useCaptureOffset := sortBy != "recently_added"

	byMonth := make(map[string]*TimelineBucket, 32)
	for index, row := range rows {
		ts := time.UnixMicro(row.SortTimeMicros).UTC()
		var year int
		var month time.Month
		if useCaptureOffset && row.CaptureOffsetMinutes != nil {
			shifted := ts.Add(time.Duration(*row.CaptureOffsetMinutes) * time.Minute)
			year, month = shifted.Year(), shifted.Month()
		} else {
			localized := ts.In(location)
			year, month = localized.Year(), localized.Month()
		}
		key := fmt.Sprintf("%04d-%02d", year, int(month))
		bucket, ok := byMonth[key]
		if !ok {
			bucket = &TimelineBucket{Month: key, Offset: index}
			byMonth[key] = bucket
		}
		bucket.Count++
	}

	buckets := make([]TimelineBucket, 0, len(byMonth))
	for _, bucket := range byMonth {
		buckets = append(buckets, *bucket)
	}
	sort.Slice(buckets, func(i, j int) bool {
		return buckets[i].Month > buckets[j].Month
	})

	return TimelineResult{
		Buckets:      buckets,
		TotalVisible: len(rows),
	}
}
