package api

import (
	authapi "server/internal/api/auth"
	musicapi "server/internal/api/music"
	placesapi "server/internal/api/places"
	sharingapi "server/internal/api/sharing"
	speciesapi "server/internal/api/species"
	systemapi "server/internal/api/system"
	"server/internal/music"
	"server/internal/places"
	"server/internal/species"

	"github.com/danielgtaylor/huma/v2"
)

// Operations are the dependencies of the Huma transport packages, one field
// per package.
type Operations struct {
	Auth    authapi.Deps
	System  systemapi.Deps
	Places  places.Service
	Species species.ReferenceService
	Music   music.Service
	Sharing sharingapi.Deps
}

// RegisterOperations adds every Huma operation to api. With a zero
// Operations it only records them, for the spec export.
func RegisterOperations(api huma.API, operations Operations) {
	authapi.Register(api, operations.Auth)
	systemapi.Register(api, operations.System)
	placesapi.Register(api, operations.Places)
	speciesapi.Register(api, operations.Species)
	musicapi.Register(api, operations.Music)
	sharingapi.Register(api, operations.Sharing)
}
