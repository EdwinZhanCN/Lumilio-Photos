package storage

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage/recovery"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

type recoveryItemPath struct {
	ID   string `path:"id" doc:"Repository UUID"`
	Item string `path:"item" doc:"Recovery item UUID"`
}

type deleteRecoveryItemInput struct {
	ID   string `path:"id" doc:"Repository UUID"`
	Item string `path:"item" doc:"Recovery item UUID"`
	// The key names the decision in the recovery receipt; it is not echoed.
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
}

type recoveryOutput struct{ Body RepositoryRecoveryDTO }

type recoveryItemOutput struct{ Body RepositoryRecoveryItemDTO }

func registerRecovery(api huma.API, deps Deps) {
	recoveryProblems := []httpx.Problem{
		documented(http.StatusBadRequest, "Bad Request"),
		documented(http.StatusUnauthorized, "Unauthorized"),
		documented(http.StatusForbidden, "Forbidden"),
		documented(http.StatusNotFound, "Not Found"),
		documented(http.StatusServiceUnavailable, "Repository unavailable"),
	}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/recovery",
		Summary:     "Get repository recovery inventory",
		Description: "Return the recovery receipts of a Repository, every preserved private file that awaits or had a decision, and the inherited Trash still held out of automatic expiry. Paths are relative to the Repository's private workspace.",
		Tags:        storageTags,
		Guards:      adminGuards,
		Problems:    recoveryProblems,
	}, func(ctx context.Context, input *repositoryPath) (*recoveryOutput, error) {
		repositoryID, err := parseRepositoryID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		inventory, err := deps.Recovery.Inventory(ctx, repositoryID)
		if err != nil {
			return nil, httpx.Fail(ctx, recoveryFailure(err))
		}
		return &recoveryOutput{Body: toRepositoryRecoveryDTO(inventory)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/recovery/items/{item}/content",
		Summary:     "Export a recovery item",
		Description: "Download the bytes of one preserved private file (uncommitted staging, an unknown file, or an unproven Studio record) as an attachment. The item is unchanged.",
		Tags:        storageTags,
		Guards:      adminGuards,
		Stream:      []string{"application/octet-stream"},
		Problems:    recoveryProblems,
	}, func(ctx context.Context, input *recoveryItemPath) (*huma.StreamResponse, error) {
		repositoryID, itemID, err := parseRecoveryItem(ctx, input)
		if err != nil {
			return nil, err
		}
		reader, item, err := deps.Recovery.OpenItem(ctx, repositoryID, itemID)
		if err != nil {
			return nil, httpx.Fail(ctx, recoveryFailure(err))
		}
		return httpx.Stream(func(w http.ResponseWriter, _ *http.Request) {
			defer reader.Close()
			header := w.Header()
			header.Set("Content-Type", "application/octet-stream")
			header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(item.Path)}))
			header.Set("X-Content-Type-Options", "nosniff")
			header.Set("Cache-Control", "no-store")
			if item.Size > 0 {
				header.Set("Content-Length", strconv.FormatInt(item.Size, 10))
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, reader)
		}), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/storage/repositories/{id}/recovery/items/{item}",
		Summary:     "Delete a recovery item",
		Description: "Remove one preserved private file from disk and record the decision in the Repository's recovery receipt. Reassociated Studio records are live state and cannot be deleted here.",
		Tags:        storageTags,
		Guards:      adminGuards,
		Problems: append(append([]httpx.Problem(nil), recoveryProblems...),
			documented(http.StatusConflict, "The item is not deletable from the inventory")),
	}, func(ctx context.Context, input *deleteRecoveryItemInput) (*recoveryItemOutput, error) {
		repositoryID, itemID, err := parseRecoveryItem(ctx, &recoveryItemPath{ID: input.ID, Item: input.Item})
		if err != nil {
			return nil, err
		}
		request := recovery.Request{Actor: "web:admin", RequestID: strings.TrimSpace(input.IdempotencyKey)}
		if actorID := adminID(ctx); actorID != nil {
			request.ActorUserID = actorID
			request.Actor = fmt.Sprintf("web:user:%d", *actorID)
		}
		item, err := deps.Recovery.DeleteItem(ctx, repositoryID, itemID, request)
		if err != nil {
			return nil, httpx.Fail(ctx, recoveryFailure(err))
		}
		return &recoveryItemOutput{Body: toRepositoryRecoveryItemDTO(item)}, nil
	})
}

func parseRepositoryID(ctx context.Context, raw string) (uuid.UUID, error) {
	repositoryID, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("invalid repository id: %w", err)))
	}
	return repositoryID, nil
}

func parseRecoveryItem(ctx context.Context, input *recoveryItemPath) (uuid.UUID, string, error) {
	repositoryID, err := parseRepositoryID(ctx, input.ID)
	if err != nil {
		return uuid.Nil, "", err
	}
	itemID := strings.TrimSpace(input.Item)
	if _, err := uuid.Parse(itemID); err != nil {
		return uuid.Nil, "", httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("invalid recovery item id: %w", err)))
	}
	return repositoryID, itemID, nil
}

func toRepositoryRecoveryDTO(inventory recovery.Inventory) RepositoryRecoveryDTO {
	out := RepositoryRecoveryDTO{
		RepositoryID:       inventory.RepositoryID.String(),
		Receipts:           make([]RepositoryRecoveryReceiptDTO, 0, len(inventory.Receipts)),
		Items:              make([]RepositoryRecoveryItemDTO, 0, len(inventory.Items)),
		Trash:              RepositoryRecoveryTrashDTO{HeldCount: inventory.TrashHeld.Count, HeldBytes: inventory.TrashHeld.Bytes},
		UnreadableReceipts: append([]string{}, inventory.UnreadableReceipts...),
	}
	for _, receipt := range inventory.Receipts {
		out.Receipts = append(out.Receipts, RepositoryRecoveryReceiptDTO{
			ID: receipt.ReceiptID, Event: string(receipt.Event), RecordedAt: receipt.RecordedAt, Actor: receipt.Actor,
			SourceRepositoryID: receipt.SourceRepositoryID,
			TrashFiles:         receipt.Trash.Files, TrashBytes: receipt.Trash.Bytes, LogFiles: receipt.Logs.Files, DerivedFiles: receipt.Derived.Files,
			AssetSidecarFiles: receipt.AssetSidecars.Files, ItemsTruncated: receipt.ItemsTruncated,
		})
	}
	for _, item := range inventory.Items {
		out.Items = append(out.Items, toRepositoryRecoveryItemDTO(item))
	}
	return out
}

func toRepositoryRecoveryItemDTO(item recovery.Item) RepositoryRecoveryItemDTO {
	actions := item.Actions
	if actions == nil {
		actions = []string{}
	}
	return RepositoryRecoveryItemDTO{
		ID: item.ItemID, ReceiptID: item.ReceiptID, Class: string(item.Class), Path: item.Path, Size: item.Size,
		Disposition: string(item.Disposition), Present: item.Present, Actions: actions,
		AssetID: item.AssetID, ResolvedAssetID: item.ResolvedAssetID, ResolvedAt: item.ResolvedAt, Detail: item.Detail,
	}
}
