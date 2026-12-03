package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage"
	"server/internal/storage/hostfs"

	"github.com/danielgtaylor/huma/v2"
)

type auditInput struct {
	// The journal clamps the page: a limit outside 1-200 is 100.
	Limit      int64  `query:"limit" default:"100" doc:"Maximum events (1-200)"`
	Offset     int64  `query:"offset" default:"0" doc:"Pagination offset"`
	TargetType string `query:"target_type" doc:"Only events about this target type"`
	TargetID   string `query:"target_id" doc:"Only events about this target"`
}

type auditOutput struct {
	Body ListLifecycleAuditEventsResponseDTO
}

type diagnosticsOutput struct{ Body StorageDiagnosticsResponseDTO }

type supportBundleOutput struct {
	ContentDisposition string `header:"Content-Disposition"`
	Body               StorageSupportBundleDTO
}

func registerDiagnostics(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/storage/diagnostics",
		Summary: "Get Storage Location and repository diagnostics",
		Tags:    repoTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, _ *struct{}) (*diagnosticsOutput, error) {
		items, err := storageDiagnostics(ctx, deps, false)
		if err != nil {
			return nil, err
		}
		return &diagnosticsOutput{Body: StorageDiagnosticsResponseDTO{GeneratedAt: time.Now().UTC(), Items: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/storage/support-bundle",
		Summary: "Download a path-redacted storage support bundle",
		Tags:    repoTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, _ *struct{}) (*supportBundleOutput, error) {
		items, err := storageDiagnostics(ctx, deps, true)
		if err != nil {
			return nil, err
		}
		events, err := deps.Repositories.ListLifecycleAudit(ctx, storage.LifecycleAuditFilter{Limit: 200})
		if err != nil {
			return nil, err
		}
		return &supportBundleOutput{
			ContentDisposition: `attachment; filename="lumilio-storage-support.json"`,
			Body: StorageSupportBundleDTO{
				GeneratedAt: time.Now().UTC(), PathsRedacted: true, Diagnostics: items,
				AuditEvents: lifecycleAuditDTOs(events, true),
			},
		}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/storage/audit",
		Summary: "List repository lifecycle audit events",
		Tags:    repoTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, input *auditInput) (*auditOutput, error) {
		events, err := deps.Repositories.ListLifecycleAudit(ctx, storage.LifecycleAuditFilter{
			TargetType: input.TargetType, TargetID: input.TargetID, Limit: input.Limit, Offset: input.Offset,
		})
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		return &auditOutput{Body: ListLifecycleAuditEventsResponseDTO{Events: lifecycleAuditDTOs(events, false)}}, nil
	})
}

// storageDiagnostics inspects every Storage Location and Repository path;
// a support bundle redacts each absolute path.
func storageDiagnostics(ctx context.Context, deps Deps, redact bool) ([]StorageDiagnosticDTO, error) {
	storageLocations, err := deps.Repositories.ListStorageLocations(ctx)
	if err != nil {
		return nil, err
	}
	repositories, err := deps.Repositories.ListRepositories()
	if err != nil {
		return nil, err
	}
	items := make([]StorageDiagnosticDTO, 0, len(storageLocations)+len(repositories))
	for _, storageLocation := range storageLocations {
		info := hostfs.InspectPath(storageLocation.Path)
		item := storageDiagnosticDTO("storage_location", storageLocation.StorageLocationID.String(), "", storageLocation.Name, storageLocation.Path, string(storageLocation.Status), storageLocation.StorageLocationID.String(), info, redact)
		item.Kind = string(storageLocation.Kind)
		item.RegisteredMountFingerprint = storageLocation.MountFingerprint
		item.MountFingerprintChanged = storageLocation.MountFingerprint != "" && info.MountFingerprint != "" && storageLocation.MountFingerprint != info.MountFingerprint
		items = append(items, item)
	}
	for _, repository := range repositories {
		info := hostfs.InspectPath(repository.Path)
		item := storageDiagnosticDTO("repository", repository.RepoID.String(), repository.StorageLocationID.String(), repository.Name, repository.Path, string(repository.Reachability), repository.RepoID.String(), info, redact)
		item.Role = string(repository.Role)
		items = append(items, item)
	}
	return items, nil
}

func storageDiagnosticDTO(targetType, targetID, parentTargetID, name, path, reachability, markerUUID string, info hostfs.PathInfo, redact bool) StorageDiagnosticDTO {
	lockInfo, _ := storage.InspectRepositoryLock(path, targetType)
	var lastCoordination *time.Time
	if !lockInfo.AcquiredAt.IsZero() {
		value := lockInfo.AcquiredAt
		lastCoordination = &value
	}
	canonical, mountSource := info.CanonicalPath, info.MountSource
	if redact {
		path, canonical, mountSource = redactSupportPath(path), redactSupportPath(canonical), redactSupportPath(mountSource)
	}
	margin := storage.CapacitySafetyMargin(info.TotalBytes)
	var budget uint64
	if info.AvailableBytes > margin {
		budget = info.AvailableBytes - margin
	}
	return StorageDiagnosticDTO{
		TargetType: targetType, TargetID: targetID, ParentTargetID: parentTargetID, Name: name, Path: path, CanonicalPath: canonical,
		Reachability: reachability, Writable: info.Writable, CapacityKnown: info.CapacityKnown,
		TotalBytes: info.TotalBytes, AvailableBytes: info.AvailableBytes,
		SafetyMarginBytes: margin, WritableBudgetBytes: budget,
		Filesystem: info.Filesystem, MountID: info.MountID, MountSource: mountSource,
		Device: info.Device, Inode: info.Inode, EffectiveUID: info.EffectiveUID, EffectiveGID: info.EffectiveGID,
		CaseBehaviorKnown: info.CaseBehaviorKnown, CaseSensitive: info.CaseSensitive,
		LockHolder: lockInfo.Holder, LastCoordination: lastCoordination,
		MarkerUUID: markerUUID, MountFingerprint: info.MountFingerprint,
		NetworkFilesystem: info.NetworkFilesystem, RemovableLikely: info.RemovableLikely,
		CloudSyncProvider: info.CloudSyncProvider,
	}
}

func lifecycleAuditDTOs(events []storage.LifecycleAuditEvent, redact bool) []LifecycleAuditEventDTO {
	items := make([]LifecycleAuditEventDTO, 0, len(events))
	for _, event := range events {
		oldPath, newPath := event.OldPath, event.NewPath
		if redact {
			oldPath, newPath = redactSupportPath(oldPath), redactSupportPath(newPath)
		}
		items = append(items, LifecycleAuditEventDTO{
			EventID: event.EventID, OccurredAt: event.OccurredAt, Actor: event.Actor, ActorUserID: event.ActorUserID,
			HostInstanceID: event.HostInstanceID, RequestID: event.RequestID, OperationID: event.OperationID,
			Action: event.Action, TargetType: event.TargetType, TargetID: event.TargetID, Source: event.Source,
			ConfirmationType: event.ConfirmationType, OldPath: oldPath, NewPath: newPath,
			Result: event.Result, FailureStage: event.FailureStage, Details: redactSupportDetails(event.Details, redact),
		})
	}
	return items
}

func redactSupportDetails(details []byte, redact bool) json.RawMessage {
	if !redact || len(details) == 0 {
		return details
	}
	var value any
	if err := json.Unmarshal(details, &value); err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	encoded, err := json.Marshal(redactSupportValue(value))
	if err != nil {
		return json.RawMessage(`{"redacted":true}`)
	}
	return encoded
}

func redactSupportValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = redactSupportValue(child)
		}
		return typed
	case []any:
		for index, child := range typed {
			typed[index] = redactSupportValue(child)
		}
		return typed
	case string:
		if containsSupportPath(typed) {
			return redactSupportPath(typed)
		}
		return typed
	default:
		return value
	}
}

func containsSupportPath(value string) bool {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\\`) {
		return true
	}
	if len(trimmed) >= 3 && trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/') {
		return true
	}
	return supportPathPattern.MatchString(value)
}

// Support data is deliberately conservative: if a free-form string appears to
// contain an absolute path, redact the complete string. This prevents path
// fragments from surviving punctuation, URI, UNC, or Windows-drive forms where
// extracting only the path would be ambiguous and easy to get wrong.
var supportPathPattern = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*:/+|\\\\|(?:^|[[:space:]\(\[\{"'=,:;])[a-z]:[\\/]|(?:^|[[:space:]\(\[\{"'=,:;])/[^/])`)

func redactSupportPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(path))
	return "<redacted:" + hex.EncodeToString(digest[:6]) + ">"
}
