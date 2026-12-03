package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"server/internal/api"
	"server/internal/api/problem"
	"server/internal/assets"
)

// ensureAssetAvailable answers, for a media route, an Asset whose original
// cannot be opened now with its asset/offline, asset/trashed, or
// asset/missing Problem.
func (h *AssetHandler) ensureAssetAvailable(c *gin.Context, id uuid.UUID, state string) bool {
	availability, err := h.assetService.Availability(c.Request.Context(), id, state)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return false
	}
	var descriptor problem.Descriptor
	switch availability {
	case assets.Offline:
		descriptor = problem.AssetOffline
	case assets.Trashed:
		descriptor = problem.AssetTrashed
	case assets.Missing:
		descriptor = problem.AssetMissing
	default:
		return true
	}
	api.WriteProblem(c, problem.New(descriptor, errors.New("asset unavailable")))
	return false
}
