package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"server/internal/api/httpx"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/hostfs"
	"server/internal/storage/storagestate"

	"github.com/danielgtaylor/huma/v2"
)

type targetsOutput struct{ Body StorageTargetsResponseDTO }

type viewOutput struct{ Body StorageViewResponseDTO }

func registerView(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/targets",
		Summary:     "List storage targets",
		Description: "Return repository selectors with read and upload admission. Omits paths, Storage Locations, capacity, and verification.",
		Tags:        storageTags,
		Guards:      targetGuards,
		Problems:    []httpx.Problem{documented(http.StatusUnauthorized, "Unauthorized")},
	}, func(context.Context, *struct{}) (*targetsOutput, error) {
		// Foreground list reads never probe disks.
		repositories, err := deps.Repositories.ListRepositories()
		if err != nil {
			return nil, err
		}
		targets := make([]StorageTargetDTO, 0, len(repositories))
		for _, repository := range repositories {
			if repository == nil {
				continue
			}
			targets = append(targets, StorageTargetDTO{
				ID:     repository.RepoID.String(),
				Name:   repository.Name,
				Role:   targetRole(repository.Role),
				Read:   admissionDecisionDTO(storage.OpenOriginalAdmission(*repository)),
				Upload: admissionDecisionDTO(storage.UploadAdmission(*repository, storage.WriteFacts{})),
			})
		}
		return &targetsOutput{Body: StorageTargetsResponseDTO{Targets: targets}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/view",
		Summary:     "Get admin storage view",
		Description: "Return Storage Locations, repositories, and capacity groups for administration.",
		Tags:        storageTags,
		Guards:      adminGuards,
		Problems: []httpx.Problem{
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
		},
	}, func(ctx context.Context, _ *struct{}) (*viewOutput, error) {
		view, err := storageView(ctx, deps)
		if err != nil {
			return nil, err
		}
		return &viewOutput{Body: view}, nil
	})
}

// storageView builds the administrator storage read model.
func storageView(ctx context.Context, deps Deps) (StorageViewResponseDTO, error) {
	storageLocations, err := deps.Repositories.ListStorageLocations(ctx)
	if err != nil {
		return StorageViewResponseDTO{}, err
	}
	repositories, err := deps.Repositories.ListRepositories()
	if err != nil {
		return StorageViewResponseDTO{}, err
	}

	locations := make([]StorageLocationViewDTO, 0, len(storageLocations))
	for _, storageLocation := range storageLocations {
		impact, err := deps.Repositories.PreviewStorageLocationRemoval(ctx, storageLocation.StorageLocationID.String())
		if err != nil {
			return StorageViewResponseDTO{}, err
		}
		locationView := StorageLocationViewDTO{
			ID:              storageLocation.StorageLocationID.String(),
			Name:            storageLocation.Name,
			Kind:            string(storageLocation.Kind),
			CanRemove:       impact.CanRemove,
			BlockingReason:  impact.BlockingReason,
			FilesPreserved:  impact.FilesPreserved,
			RepositoryCount: impact.RepositoryCount,
		}
		policy, err := deps.Repositories.StorageLocationActionPolicyFor(ctx, storageLocation)
		if err != nil {
			return StorageViewResponseDTO{}, fmt.Errorf("derive storage location actions: %w", err)
		}
		locationView.Actions, locationView.UnavailableActions = storageLocationActionDTOs(policy)
		locations = append(locations, locationView)
	}

	capacityGroups, repoGroupIDs, repoStorage := capacityGroups(repositories)
	repoViews := make([]StorageRepositoryViewDTO, 0, len(repositories))
	for index, repository := range repositories {
		if repository == nil {
			continue
		}
		view, err := repositoryView(ctx, deps, *repository)
		if err != nil {
			return StorageViewResponseDTO{}, err
		}
		if groupID, ok := repoGroupIDs[index]; ok {
			view.CapacityGroupID = &groupID
		}
		if sampled, ok := repoStorage[index]; ok {
			view.MountPath = sampled.MountPath
			view.Filesystem = sampled.Filesystem
		}
		repoViews = append(repoViews, view)
	}

	return StorageViewResponseDTO{
		StorageLocations: locations,
		Repositories:     repoViews,
		CapacityGroups:   capacityGroups,
		ObservedAt:       time.Now().UTC(),
	}, nil
}

// repositoryView is one Repository's row of the storage view: its policy,
// catalog counts, pending recovery items, and latest verification.
func repositoryView(ctx context.Context, deps Deps, repository repo.Repository) (StorageRepositoryViewDTO, error) {
	view := StorageRepositoryViewDTO{
		ID:                repository.RepoID.String(),
		Name:              repository.Name,
		Role:              targetRole(repository.Role),
		StorageLocationID: repository.StorageLocationID.String(),
		Reachability:      string(repository.Reachability),
		WritePolicy: StorageRepositoryWritePolicyDTO{
			Activity:    string(repository.Activity),
			PauseReason: repository.PauseReason,
		},
		Activity: string(repository.Activity),
	}
	policy, err := deps.Repositories.RepositoryActionPolicyFor(ctx, repository)
	if err != nil {
		return view, fmt.Errorf("derive repository actions: %w", err)
	}
	view.Actions, view.UnavailableActions = repositoryActionDTOs(policy)
	if deps.Counts != nil {
		counts, err := deps.Counts.Counts(ctx, repository.RepoID)
		if err != nil {
			return view, err
		}
		assets := counts.Assets
		view.AssetCount = &assets
		view.MissingCount, view.TrashCount, view.TrashBytes = counts.Missing, counts.Trash, counts.TrashBytes
		view.TrashHeldCount = counts.TrashHeldCount
	}
	if deps.Recovery != nil && repository.Reachability == storagestate.RepositoryReachabilityActive {
		// The inventory lives in the Repository's receipts; a Repository
		// that cannot be read right now simply shows no pending items.
		if inventory, err := deps.Recovery.Inventory(ctx, repository.RepoID); err == nil {
			for _, item := range inventory.Items {
				if item.Present && len(item.Actions) > 0 {
					view.RecoveryItemCount++
				}
			}
		}
	}
	if deps.Scans != nil {
		scanRun, err := deps.Scans.GetLatestScan(ctx, repository.RepoID.String())
		switch {
		case err == nil:
			view.Verification = &StorageRepositoryVerificationSummaryDTO{
				OperationID: scanRun.ScanID.String(),
				Status:      scanRun.Status,
				Mode:        scanRun.Trigger,
			}
		case !errors.Is(err, sql.ErrNoRows):
			return view, fmt.Errorf("load verification summary: %w", err)
		}
	}
	return view, nil
}

func admissionDecisionDTO(decision storage.AdmissionDecision) AdmissionDecisionDTO {
	reasons := decision.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	return AdmissionDecisionDTO{Allowed: decision.Allowed, Reasons: reasons}
}

func targetRole(role storagestate.RepoRole) string {
	switch role {
	case storagestate.RepoRolePrimary:
		return "primary"
	default:
		return "regular"
	}
}

// capacityGroups samples every Repository path once and returns the
// capacity pools, each Repository's pool id, and the sampled per-Repository
// storage facts the admin read model needs to name the backing storage.
func capacityGroups(repositories []*repo.Repository) ([]StorageCapacityGroupDTO, map[int]string, map[int]hostfs.PathInfo) {
	infos := make([]hostfs.PathInfo, len(repositories))
	repoStorage := make(map[int]hostfs.PathInfo, len(repositories))
	for index, repository := range repositories {
		if repository == nil {
			continue
		}
		infos[index] = hostfs.InspectPathReadOnly(repository.Path)
		repoStorage[index] = infos[index]
	}
	grouped := hostfs.GroupCapacityByBackingStorage(infos)
	groups := make([]StorageCapacityGroupDTO, 0, len(grouped))
	repoGroupIDs := make(map[int]string, len(repositories))
	for groupIndex, group := range grouped {
		groupID := strconv.Itoa(groupIndex)
		groups = append(groups, StorageCapacityGroupDTO{
			ID:             groupID,
			GroupingKnown:  group.GroupingKnown,
			CapacityKnown:  group.CapacityKnown,
			TotalBytes:     group.TotalBytes,
			AvailableBytes: group.AvailableBytes,
		})
		for _, memberIndex := range group.MemberIndices {
			repoGroupIDs[memberIndex] = groupID
		}
	}
	return groups, repoGroupIDs, repoStorage
}

// storageLocationActionDTOs is repositoryActionDTOs for the kind-aware
// Storage Location policy; both lists are always present.
func storageLocationActionDTOs(policy storage.StorageLocationActionPolicy) ([]string, []RepositoryActionBlockDTO) {
	actions := make([]string, 0, len(policy.Verdicts))
	blocked := make([]RepositoryActionBlockDTO, 0)
	for _, verdict := range policy.Verdicts {
		if verdict.Allowed() {
			actions = append(actions, string(verdict.Action))
			continue
		}
		blocked = append(blocked, RepositoryActionBlockDTO{
			Action: string(verdict.Action), Blockers: storage.BlockerCodes(verdict.Blockers),
			Alternatives: storage.AlternativeCodes(verdict.Alternatives),
		})
	}
	return actions, blocked
}

// repositoryActionDTOs splits the role-aware policy into the admitted action
// codes and the explained withheld ones. Both lists are always present so the
// Web never confuses "no actions" with "actions unknown".
func repositoryActionDTOs(policy storage.RepositoryActionPolicy) ([]string, []RepositoryActionBlockDTO) {
	actions := make([]string, 0, len(policy.Verdicts))
	blocked := make([]RepositoryActionBlockDTO, 0)
	for _, verdict := range policy.Verdicts {
		if verdict.Allowed() {
			actions = append(actions, string(verdict.Action))
			continue
		}
		blocked = append(blocked, RepositoryActionBlockDTO{
			Action: string(verdict.Action), Blockers: storage.BlockerCodes(verdict.Blockers),
			Alternatives: storage.AlternativeCodes(verdict.Alternatives),
		})
	}
	return actions, blocked
}
