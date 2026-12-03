package dto

import (
	"server/internal/storage"
)

// SetupPrimaryRecoveryDTO counts the private state an adoption preserves
// by class: Trash under a hold, Studio records awaiting proof, asset
// sidecars (rating, liked, user tags) kept in place, staging kept for
// export, unknown files kept untouched.
type SetupPrimaryRecoveryDTO struct {
	TrashFiles        int   `json:"trash_files" example:"2"`
	TrashBytes        int64 `json:"trash_bytes" example:"4096"`
	StudioRecords     int   `json:"studio_records" example:"1"`
	AssetSidecarFiles int   `json:"asset_sidecar_files" example:"340"`
	StagingFiles      int   `json:"staging_files" example:"2"`
	UnknownFiles      int   `json:"unknown_files" example:"1"`
	LogFiles          int   `json:"log_files" example:"2"`
	DerivedFiles      int   `json:"derived_files" example:"12"`
	Receipts          int   `json:"receipts" example:"0"`
}

// ToSetupPrimaryRecoveryDTO folds a receipt into class counts. Summarized
// classes carry their own counts; every listed item that is neither a
// Studio record nor staging, and every item past the receipt's limit, is
// unknown.
func ToSetupPrimaryRecoveryDTO(receipt storage.RecoveryReceipt, receipts int) *SetupPrimaryRecoveryDTO {
	counts := &SetupPrimaryRecoveryDTO{
		TrashFiles: receipt.Trash.Files, TrashBytes: receipt.Trash.Bytes, AssetSidecarFiles: receipt.AssetSidecars.Files,
		LogFiles: receipt.Logs.Files, DerivedFiles: receipt.Derived.Files, UnknownFiles: receipt.ItemsTruncated, Receipts: receipts,
	}
	for _, item := range receipt.Items {
		switch item.Class {
		case storage.PrivateClassStudio:
			counts.StudioRecords++
		case storage.PrivateClassStaging:
			counts.StagingFiles++
		default:
			counts.UnknownFiles++
		}
	}
	return counts
}

// AdoptPrimaryRepositoryRequestDTO is the explicit adoption of the
// Repository already at the primary target. Every field binds the command
// to the review the administrator saw: the identity, the token, and the
// risks acknowledged for that placement.
type AdoptPrimaryRepositoryRequestDTO struct {
	ExpectedRepositoryID string   `json:"expected_repository_id" binding:"required" example:"550e8400-e29b-41d4-a716-446655440000"`
	AssessmentToken      string   `json:"assessment_token" binding:"required" example:"v1.0123456789abcdef"`
	AcknowledgedRisks    []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// AdoptPrimaryRepositoryResponseDTO returns the adopted Primary Repository,
// the acknowledged risks, and what the adoption preserved. The recovery
// inventory on the Storage page carries every item afterwards.
type AdoptPrimaryRepositoryResponseDTO struct {
	Repository        RepositoryDTO `json:"repository"`
	AcknowledgedRisks []string      `json:"acknowledged_risks"`
	// RecoveryReceiptID names the adopt receipt; empty when the tree carried
	// no private state.
	RecoveryReceiptID string                   `json:"recovery_receipt_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Recovery          *SetupPrimaryRecoveryDTO `json:"recovery,omitempty"`
	LayoutRepaired    []string                 `json:"layout_repaired,omitempty" example:".lumilio"`
	Replayed          bool                     `json:"replayed"`
}

// ToAdoptPrimaryRepositoryResponseDTO projects the adoption result.
func ToAdoptPrimaryRepositoryResponseDTO(result *storage.AdoptPrimaryResult, repository RepositoryDTO) AdoptPrimaryRepositoryResponseDTO {
	risks := storage.RiskCodes(result.AcknowledgedRisks)
	if risks == nil {
		risks = []string{}
	}
	response := AdoptPrimaryRepositoryResponseDTO{
		Repository: repository, AcknowledgedRisks: risks, RecoveryReceiptID: result.ReceiptID,
		LayoutRepaired: append([]string(nil), result.LayoutRepaired...), Replayed: result.Replayed,
	}
	if result.Receipt != nil {
		response.Recovery = ToSetupPrimaryRecoveryDTO(*result.Receipt, 0)
	}
	return response
}
