package upload

import "lumilio.dev/server/internal/receipt"

// Operation status strings of the API (`UploadOperationStatusDTO.status`).
const (
	statusPending   = "pending"
	statusCompleted = "completed"
	statusFailed    = "failed"
)

// OperationStatus is the only producer of the status of an accepted upload
// (upload-operation-status; I-7, INV-12): the state of its ingest receipt,
// except that a completed receipt reads `pending` until its Asset is listed
// (`legacy: server/internal/ingest/upload/service.go:411-414`).
//
// listable is the one fact `upload/store` reads with assetstore.Listable: the
// primary Asset of the Asset's media item has had its first analyze applied,
// ended terminal or failed once; an Asset that is gone, not active or in no
// media item has nothing to wait for and reads listed (the caller passes true).
// An absent receipt (receipt.None) is StatusNone: the upload is left out of
// the list.
func OperationStatus(r receipt.State, listable bool) Status {
	switch r {
	case receipt.Pending:
		return StatusPending
	case receipt.Completed:
		if listable {
			return StatusCompleted
		}
		return StatusPending
	case receipt.Failed:
		return StatusFailed
	case receipt.None:
		return StatusNone
	}
	return StatusNone
}

// Terminal reports whether the ingest finished, successfully or not.
func (s Status) Terminal() bool { return s == StatusCompleted || s == StatusFailed }

// Success is the DTO's `success`: only a completed upload.
func (s Status) Success() bool { return s == StatusCompleted }

// Text is the status as the API writes it. StatusNone has none: the operation
// is not in the response.
func (s Status) Text() (string, bool) {
	switch s {
	case StatusPending:
		return statusPending, true
	case StatusCompleted:
		return statusCompleted, true
	case StatusFailed:
		return statusFailed, true
	case StatusNone:
		return "", false
	}
	return "", false
}

// Operation is one upload as its client sees it.
type Operation struct {
	ReceiptID string
	Filename  string
	Status    Status
}
