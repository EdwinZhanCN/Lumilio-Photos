package api

import (
	agentapi "server/internal/api/agent"
	"server/internal/api/assetbrowse"
	"server/internal/api/assetmedia"
	assetsapi "server/internal/api/assets"
	authapi "server/internal/api/auth"
	cloudapi "server/internal/api/cloud"
	duplicatesapi "server/internal/api/duplicates"
	eventsapi "server/internal/api/events"
	musicapi "server/internal/api/music"
	peopleapi "server/internal/api/people"
	placesapi "server/internal/api/places"
	searchapi "server/internal/api/search"
	sharingapi "server/internal/api/sharing"
	speciesapi "server/internal/api/species"
	stacksapi "server/internal/api/stacks"
	storageapi "server/internal/api/storage"
	systemapi "server/internal/api/system"
	"server/internal/api/uploads"
	"server/internal/duplicates"
	"server/internal/ingest/cloud"
	"server/internal/music"
	"server/internal/places"
	"server/internal/species"

	"github.com/danielgtaylor/huma/v2"
)

// Operations are the dependencies of the Huma transport packages, one field
// per package.
type Operations struct {
	Auth       authapi.Deps
	System     systemapi.Deps
	Places     places.Service
	Species    species.ReferenceService
	Music      music.Service
	Sharing    sharingapi.Deps
	People     peopleapi.Deps
	Stacks     stacksapi.Deps
	Duplicates duplicates.Service
	Search     searchapi.Deps
	Uploads    uploads.Deps
	Browse     assetbrowse.Deps
	Media      assetmedia.Deps
	Assets     assetsapi.Deps
	Storage    storageapi.Deps
	Cloud      cloud.CloudSyncService
	Events     eventsapi.Deps
	Agent      agentapi.Deps
}

// RegisterOperations adds every Huma operation to api and finishes its
// OpenAPI document (the Problem schemas of every error response). With a
// zero Operations it only records them, for the spec export.
func RegisterOperations(api huma.API, operations Operations) {
	authapi.Register(api, operations.Auth)
	systemapi.Register(api, operations.System)
	placesapi.Register(api, operations.Places)
	speciesapi.Register(api, operations.Species)
	musicapi.Register(api, operations.Music)
	sharingapi.Register(api, operations.Sharing)
	peopleapi.Register(api, operations.People)
	stacksapi.Register(api, operations.Stacks)
	duplicatesapi.Register(api, operations.Duplicates)
	searchapi.Register(api, operations.Search)
	// The literal /assets paths come before the /assets/{id} ones of
	// assetsapi, for a router that matches in registration order.
	uploads.Register(api, operations.Uploads)
	assetbrowse.Register(api, operations.Browse)
	assetmedia.Register(api, operations.Media)
	assetsapi.Register(api, operations.Assets)
	storageapi.Register(api, operations.Storage)
	cloudapi.Register(api, operations.Cloud)
	eventsapi.Register(api, operations.Events)
	agentapi.Register(api, operations.Agent)
	documentProblems(api.OpenAPI())
}
