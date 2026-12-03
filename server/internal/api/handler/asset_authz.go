package handler

import (
	"server/internal/api/assetquery"
	"server/internal/assets"

	"github.com/gin-gonic/gin"
)

// applyAssetOwnershipScope limits params to the signed-in non-administrator's
// Assets.
func applyAssetOwnershipScope(c *gin.Context, params assets.QueryAssetsParams) assets.QueryAssetsParams {
	user, _ := currentUserFromContext(c)
	return assetquery.ScopeToOwner(params, user)
}
