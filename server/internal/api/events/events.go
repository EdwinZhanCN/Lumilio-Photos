package events

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	sharingapi "server/internal/api/sharing"
	"server/internal/event"
	"server/internal/sharing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the Event operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Events *event.Service
	// Relations reads the typed Event and Person relations.
	Relations *event.RelationService
	// Shares records an Event's share snapshot inside the transaction that
	// resolves it.
	Shares sharing.ResolvedSnapshotShareService
}

// guards are the guards of the events group, in order.
var guards = []httpx.Guard{httpx.Auth, httpx.Initialized}

// personGuards are those of the people group (the setup gate and optional
// authentication) followed by the route's own authentication.
var personGuards = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth, httpx.Auth}

type eventCursor struct {
	Version       int    `json:"v"`
	StartAt       int64  `json:"start_at"`
	EventID       string `json:"event_id"`
	RepositoryID  string `json:"repository_id,omitempty"`
	IncludeHidden bool   `json:"include_hidden,omitempty"`
}

type listInput struct {
	RepositoryID  string `query:"repository_id" doc:"Optional repository UUID filter"`
	IncludeHidden bool   `query:"include_hidden" default:"false" doc:"Include Events hidden from the default grid"`
	Limit         int    `query:"limit" default:"50" minimum:"1" maximum:"100" doc:"Page size"`
	Cursor        string `query:"cursor" doc:"Opaque cursor"`
}

type listOutput struct{ Body EventListPageDTO }

type eventInput struct {
	ID           string `path:"id" doc:"Event UUID"`
	RepositoryID string `query:"repository_id" doc:"Optional repository Browse Scope"`
}

type detailOutput struct{ Body EventDetailDTO }

type assetsInput struct {
	ID           string `path:"id" doc:"Event UUID"`
	RepositoryID string `query:"repository_id" doc:"Optional repository Browse Scope"`
	Limit        int    `query:"limit" default:"100" minimum:"1" maximum:"500" doc:"Page size"`
}

type assetsOutput struct{ Body EventAssetsPageDTO }

type patchInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventPatchRequestDTO
}

type mutationOutput struct{ Body EventMutationResponseDTO }

type rebuildInput struct{ Body EventRebuildRequestDTO }

type rebuildOutput struct{ Body EventRebuildAcceptedDTO }

type statusOutput struct{ Body EventRebuildStatusDTO }

type rebuildStateInput struct{ Body EventRebuildStateRequestDTO }

type shareInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventShareRequestDTO
}

type shareOutput struct {
	Body sharingapi.CreateShareLinkResponseDTO
}

type relationsInput struct {
	ID string `path:"id" doc:"Event UUID"`
}

type relationsOutput struct{ Body EventRelationsResponseDTO }

type personInput struct {
	ID int32 `path:"id" minimum:"1" doc:"Person ID"`
}

type personRelationsInput struct {
	ID       int32  `path:"id" minimum:"1" doc:"Person ID"`
	Relation string `query:"relation" required:"true" enum:"co_occurs_with" doc:"Relation type"`
}

type mergeInput struct{ Body EventMergeRequestDTO }

type splitInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventSplitRequestDTO
}

type removeMemberInput struct {
	ID          string `path:"id" doc:"Event UUID"`
	MediaItemID string `path:"mediaItemId" doc:"Media item UUID"`
}

type addMembersInput struct {
	ID   string `path:"id" doc:"Event UUID"`
	Body EventAddMembersRequestDTO
}

// Register adds the Event operations, and the Person relations they derive,
// to api.
func Register(api huma.API, deps Deps) {
	registerOwnerOperations(api, deps)
	registerEventOperations(api, deps)
	registerPersonRelations(api, deps)
}

// registerOwnerOperations registers the literal /events paths, before the
// /events/{id} ones, for a router that matches in registration order.
func registerOwnerOperations(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/events",
		Summary:     "List Events",
		Description: "List owner-scoped Events, optionally projecting membership counts and covers to one repository.",
		Tags:        []string{"events"},
		Guards:      guards,
	}, func(ctx context.Context, input *listInput) (*listOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		repositoryID, err := optionalRepository(ctx, input.RepositoryID)
		if err != nil {
			return nil, err
		}
		repositoryFilter := ""
		if repositoryID.Valid {
			repositoryFilter = repositoryID.UUID.String()
		}
		var cursor eventCursor
		if input.Cursor != "" {
			body, err := base64.RawURLEncoding.DecodeString(input.Cursor)
			if err != nil || json.Unmarshal(body, &cursor) != nil || cursor.Version != 1 ||
				uuid.Validate(cursor.EventID) != nil || cursor.RepositoryID != repositoryFilter ||
				cursor.IncludeHidden != input.IncludeHidden {
				return nil, badRequest(ctx, errors.New("invalid cursor"))
			}
		}
		ids, err := deps.Events.ListIDs(ctx, ownerID, event.ListFilter{
			RepositoryID: repositoryFilter, IncludeHidden: input.IncludeHidden,
			AfterEventID: cursor.EventID, AfterStartAt: cursor.StartAt,
		}, input.Limit+1)
		if err != nil {
			return nil, err
		}
		response := EventListPageDTO{Events: []EventSummaryDTO{}}
		hasMore := len(ids) > input.Limit
		if hasMore {
			ids = ids[:input.Limit]
		}
		for _, id := range ids {
			summary, err := deps.Events.Resolver().Resolve(ctx, ownerID, id)
			if err != nil {
				return nil, err
			}
			if repositoryFilter != "" {
				summary, err = deps.Events.Resolver().ProjectToRepository(ctx, ownerID, summary, repositoryFilter)
				if err != nil {
					return nil, err
				}
			}
			response.Events = append(response.Events, eventSummaryDTO(summary))
		}
		if hasMore && len(response.Events) > 0 {
			last := response.Events[len(response.Events)-1]
			body, _ := json.Marshal(eventCursor{
				Version: 1, StartAt: last.StartAt, EventID: last.EventID,
				RepositoryID: repositoryFilter, IncludeHidden: input.IncludeHidden,
			})
			response.NextCursor = base64.RawURLEncoding.EncodeToString(body)
		}
		return &listOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/events/rebuild/status",
		Summary: "Get Event rebuild status",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, _ *struct{}) (*statusOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		return rebuildStatus(ctx, deps, ownerID)
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/events/rebuild",
		Summary: "Rebuild Events",
		Tags:    []string{"events"},
		Guards:  guards,
		Status:  http.StatusAccepted,
	}, func(ctx context.Context, input *rebuildInput) (*rebuildOutput, error) {
		ownerID, err := targetOwner(ctx, input.Body.OwnerID)
		if err != nil {
			return nil, err
		}
		request, err := deps.Events.RequestRebuild(ctx, ownerID)
		if err != nil {
			return nil, err
		}
		return &rebuildOutput{Body: EventRebuildAcceptedDTO{
			RunID: request.RunID, OwnerID: ownerID, RequestedRevision: request.RequestedRevision,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPatch,
		Path:    "/api/v1/events/rebuild/state",
		Summary: "Set Event rebuild state",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *rebuildStateInput) (*statusOutput, error) {
		ownerID, err := targetOwner(ctx, input.Body.OwnerID)
		if err != nil {
			return nil, err
		}
		if err := deps.Events.SetRebuildPaused(ctx, ownerID, input.Body.Paused); err != nil {
			return nil, err
		}
		// The status is the caller's own, whichever owner was changed.
		callerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		return rebuildStatus(ctx, deps, callerID)
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/events/merge",
		Summary: "Merge Events",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *mergeInput) (*mutationOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		summary, err := deps.Events.Merge(ctx, ownerID, input.Body.EventIDs, input.Body.SurvivorEventID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return mutated(summary), nil
	})
}

func registerEventOperations(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/events/{id}",
		Summary: "Get Event",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *eventInput) (*detailOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		summary, err := deps.Events.Resolver().Resolve(ctx, ownerID, input.ID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		repositoryID, err := optionalRepository(ctx, input.RepositoryID)
		if err != nil {
			return nil, err
		}
		if repositoryID.Valid {
			summary, err = deps.Events.Resolver().ProjectToRepository(ctx, ownerID, summary, repositoryID.UUID.String())
			if err != nil {
				return nil, failure(ctx, err)
			}
		}
		return &detailOutput{Body: EventDetailDTO{
			EventSummaryDTO:  eventSummaryDTO(summary),
			AlgorithmVersion: event.AlgorithmVersion,
			PendingRebuild:   deps.Events.PendingRebuild(ctx, ownerID),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/events/{id}/assets",
		Summary: "Get Event assets",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *assetsInput) (*assetsOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		repositoryID, err := optionalRepository(ctx, input.RepositoryID)
		if err != nil {
			return nil, err
		}
		var assets []event.ResolvedAsset
		var omitted int
		if repositoryID.Valid {
			assets, omitted, err = deps.Events.Resolver().OrderedAssetsForRepository(ctx, ownerID, input.ID, repositoryID.UUID.String(), input.Limit)
		} else {
			assets, omitted, err = deps.Events.Resolver().OrderedAssets(ctx, ownerID, input.ID, input.Limit)
		}
		if err != nil {
			return nil, failure(ctx, err)
		}
		response := EventAssetsPageDTO{Assets: make([]EventAssetDTO, len(assets)), OmittedMembers: omitted}
		for i, asset := range assets {
			response.Assets[i] = EventAssetDTO(asset)
		}
		return &assetsOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/events/{id}/relations",
		Summary: "Get Event relations",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *relationsInput) (*relationsOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		result, err := deps.Relations.ForEvent(ctx, ownerID, input.ID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return &relationsOutput{Body: EventRelationsResponseDTO{
			Relations: result.Relations, Complete: result.Complete, SourceVersion: result.SourceVersion,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPatch,
		Path:    "/api/v1/events/{id}",
		Summary: "Update Event",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *patchInput) (*mutationOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		if (request.TitleOverride != nil && request.ClearTitleOverride) ||
			(request.CoverMediaItemID != nil && request.ClearCoverOverride) {
			return nil, badRequest(ctx, errors.New("contradictory set and clear"))
		}
		summary, err := deps.Events.Resolver().Resolve(ctx, ownerID, input.ID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		title := summary.TitleOverride
		if request.ClearTitleOverride {
			title = nil
		} else if request.TitleOverride != nil {
			value := strings.TrimSpace(*request.TitleOverride)
			if value == "" {
				return nil, badRequest(ctx, errors.New("empty title"))
			}
			title = &value
		}
		// A generated cover is presentation output, not a user override. A
		// rename/hide-only patch must preserve a nil override so the next
		// rebuild can select a new generated cover when membership changes.
		cover := summary.CoverOverrideMediaItem
		if request.ClearCoverOverride {
			cover = nil
		} else if request.CoverMediaItemID != nil {
			if uuid.Validate(*request.CoverMediaItemID) != nil {
				return nil, badRequest(ctx, errors.New("invalid cover"))
			}
			cover = request.CoverMediaItemID
		}
		hidden := summary.Hidden
		if request.IsHidden != nil {
			hidden = *request.IsHidden
		}
		if err := deps.Events.UpdateUserState(ctx, ownerID, summary.EventID, title, cover, hidden); err != nil {
			return nil, failure(ctx, err)
		}
		updated, err := deps.Events.Resolver().Resolve(ctx, ownerID, summary.EventID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return &mutationOutput{Body: EventMutationResponseDTO{
			Event: eventSummaryDTO(updated), PendingRebuild: deps.Events.PendingRebuild(ctx, ownerID),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/events/{id}/share",
		Summary: "Share Event",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *shareInput) (*shareOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		var created sharingapi.CreateShareLinkResponseDTO
		err = deps.Events.ShareSnapshot(ctx, ownerID, input.ID, sharing.ShareLinkMaxAssets,
			func(ctx context.Context, tx *sql.Tx, assetIDs []uuid.UUID, sourceRef string) error {
				if len(assetIDs) > sharing.ShareLinkMaxAssets {
					return sharing.ErrShareLinkTooLarge
				}
				link, token, err := deps.Shares.CreateResolvedSnapshotTx(ctx, tx, sharing.ShareLinkCreateParams{
					OwnerID: ownerID, OwnerScope: &ownerID, Title: request.Title,
					Description: request.Description, ExpiresInDays: request.ExpiresInDays,
					AllowDownload: request.AllowDownload, IncludeOriginals: request.IncludeOriginals,
				}, assetIDs, sourceRef)
				if err != nil {
					return err
				}
				created = sharingapi.CreateShareLinkResponseDTO{ShareLinkDTO: sharingapi.ToShareLinkDTO(link), Token: token}
				return nil
			})
		if errors.Is(err, sharing.ErrShareLinkTooLarge) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
		}
		if err != nil {
			return nil, failure(ctx, err)
		}
		return &shareOutput{Body: created}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/events/{id}/split",
		Summary: "Split Event",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *splitInput) (*mutationOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		summary, err := deps.Events.Split(ctx, ownerID, input.ID, input.Body.BeforeMediaItemID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return mutated(summary), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/events/{id}/members",
		Summary: "Add Event members",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *addMembersInput) (*mutationOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		summary, err := deps.Events.AddAssets(ctx, ownerID, input.ID, input.Body.AssetIDs)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return mutated(summary), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodDelete,
		Path:    "/api/v1/events/{id}/members/{mediaItemId}",
		Summary: "Remove Event member",
		Tags:    []string{"events"},
		Guards:  guards,
	}, func(ctx context.Context, input *removeMemberInput) (*mutationOutput, error) {
		ownerID, err := owner(ctx)
		if err != nil {
			return nil, err
		}
		summary, err := deps.Events.RemoveMember(ctx, ownerID, input.ID, input.MediaItemID)
		if err != nil {
			return nil, failure(ctx, err)
		}
		return mutated(summary), nil
	})
}

func registerPersonRelations(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/people/{id}/events",
		Summary: "Get a Person's Events",
		Tags:    []string{"people"},
		Guards:  personGuards,
	}, func(ctx context.Context, input *personInput) (*relationsOutput, error) {
		return personRelations(ctx, deps, input.ID, "appears_in")
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/people/{id}/relations",
		Summary: "Get Person relations",
		Tags:    []string{"people"},
		Guards:  personGuards,
	}, func(ctx context.Context, input *personRelationsInput) (*relationsOutput, error) {
		return personRelations(ctx, deps, input.ID, input.Relation)
	})
}

// personRelations answers the Person's direct relations of one type.
func personRelations(ctx context.Context, deps Deps, personID int32, relation string) (*relationsOutput, error) {
	ownerID, err := owner(ctx)
	if err != nil {
		return nil, err
	}
	result, err := deps.Relations.ForPerson(ctx, ownerID, personID)
	if err != nil {
		return nil, failure(ctx, err)
	}
	filtered := result.Relations[:0]
	for _, item := range result.Relations {
		if item.Relation == relation {
			filtered = append(filtered, item)
		}
	}
	return &relationsOutput{Body: EventRelationsResponseDTO{
		Relations: filtered, Complete: result.Complete, SourceVersion: result.SourceVersion,
	}}, nil
}

// rebuildStatus answers the owner's rebuild status.
func rebuildStatus(ctx context.Context, deps Deps, ownerID int32) (*statusOutput, error) {
	status, err := deps.Events.RebuildStatus(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return &statusOutput{Body: EventRebuildStatusDTO(status)}, nil
}

func mutated(summary event.Summary) *mutationOutput {
	return &mutationOutput{Body: EventMutationResponseDTO{Event: eventSummaryDTO(summary), PendingRebuild: true}}
}

// owner is the signed-in user, whose Events every operation reads.
func owner(ctx context.Context) (int32, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return 0, err
	}
	return int32(user.UserID), nil
}

// targetOwner is the owner a rebuild command changes: the caller, or the
// named owner for an administrator (403 for anyone else).
func targetOwner(ctx context.Context, requested *int32) (int32, error) {
	ownerID, err := owner(ctx)
	if err != nil {
		return 0, err
	}
	if requested == nil || *requested == ownerID {
		return ownerID, nil
	}
	if httpx.OwnerScope(ctx) != nil {
		return 0, httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("admin required")))
	}
	return *requested, nil
}

// failure answers an Event error: 404 for a missing Event, 409 for a
// refused correction, a paused or stale rebuild, and 500 otherwise.
func failure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, event.ErrNotFound):
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	case errors.Is(err, event.ErrConstraintConflict), errors.Is(err, event.ErrWouldBeEmpty),
		errors.Is(err, event.ErrPaused), errors.Is(err, event.ErrStaleRevision):
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	default:
		return err
	}
}

func badRequest(ctx context.Context, err error) error {
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
}

// optionalRepository reads the optional repository_id; one that is not a
// UUID is a 400.
func optionalRepository(ctx context.Context, raw string) (uuid.NullUUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return uuid.NullUUID{}, nil
	}
	repositoryID, err := uuid.Parse(raw)
	if err != nil {
		return uuid.NullUUID{}, badRequest(ctx, err)
	}
	return uuid.NullUUID{UUID: repositoryID, Valid: true}, nil
}

func eventSummaryDTO(summary event.Summary) EventSummaryDTO {
	return EventSummaryDTO{
		EventID: summary.EventID, RedirectedFrom: summary.RedirectedFrom,
		StartAt: summary.StartAt, EndAt: summary.EndAt, Timezone: summary.Timezone,
		TitleOverride: summary.TitleOverride, CoverMediaItemID: summary.CoverMediaItem,
		CoverAssetID: summary.CoverAssetID,
		IsHidden:     summary.Hidden, MediaCount: summary.MediaCount,
		DisplayableCount: summary.DisplayableCount,
		CanonicalCount:   summary.CanonicalMediaCount, ProjectedCount: summary.ProjectedMediaCount,
	}
}
