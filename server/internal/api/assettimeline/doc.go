// Package assettimeline serves the monthly browse timeline.
//
// [QueryAssetTimeline] answers POST /api/v1/assets/timeline. It binds the
// same filter, sort, and viewer timezone as the asset wall
// ([server/internal/api/assetquery]), asks [server/internal/assets.Service]
// for one bucket per month, and returns each bucket's count and list offset.
package assettimeline
