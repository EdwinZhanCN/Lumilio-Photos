package http

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/upload"
)

// maxReceipts is how many receipt ids one request may name.
const maxReceipts = 100

// UploadOperationStatusDTO is the contract's UploadOperationStatusDTO.
type UploadOperationStatusDTO struct {
	ReceiptID string               `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	FileName  string               `json:"file_name" example:"photo.jpg"`
	Status    string               `json:"status" example:"completed"`
	Terminal  bool                 `json:"terminal" example:"true"`
	Success   bool                 `json:"success" example:"true"`
	Problem   *ProblemReferenceDTO `json:"problem,omitempty"`
}

// UploadOperationStatusResponseDTO is the contract's
// UploadOperationStatusResponseDTO.
type UploadOperationStatusResponseDTO struct {
	Operations httpapi.List[UploadOperationStatusDTO] `json:"operations"`
}

// parseReceiptIDs reads `receipt_ids`: 1 to 100 comma-separated UUIDs.
func parseReceiptIDs(raw string) ([]id.ID, error) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) > maxReceipts || (len(parts) == 1 && strings.TrimSpace(parts[0]) == "") {
		return nil, errors.New("receipt_ids must contain between 1 and 100 IDs")
	}
	ids := make([]id.ID, 0, len(parts))
	for _, p := range parts {
		rid, err := id.Parse(strings.TrimSpace(p))
		if err != nil {
			return nil, errors.New("receipt_ids must be UUIDs")
		}
		ids = append(ids, rid)
	}
	return ids, nil
}

var errNoOwner = errors.New("upload owner is unavailable")

// statuses reads the caller's receipts of ids. The caller must be signed in:
// an administrator reads only the receipts of uploads that are theirs, as the
// old read filtered by owner (legacy: operationStatuses).
func statuses(svc Reads, c *httpapi.Call, ids []id.ID) ([]UploadOperationStatusDTO, error) {
	if c.Principal == nil {
		return nil, errNoOwner
	}
	ops, err := svc.Operations(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Principal.User, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UploadOperationStatusDTO, 0, len(ops))
	for _, op := range ops {
		text, ok := op.Status.Text()
		if !ok {
			continue
		}
		dto := UploadOperationStatusDTO{ReceiptID: op.ReceiptID, FileName: op.Filename, Status: text, Terminal: op.Status.Terminal(), Success: op.Status.Success()}
		if op.Status == upload.StatusFailed {
			dto.Problem = referenceOf(true, "receipt:"+op.ReceiptID)
		}
		out = append(out, dto)
	}
	return out, nil
}

func operations(svc Reads, c *httpapi.Call, in *OperationsInput) (*OperationsOutput, error) {
	ids, err := parseReceiptIDs(in.ReceiptIDs)
	if err != nil {
		return nil, badRequest(err)
	}
	out, err := statuses(svc, c, ids)
	if err != nil {
		return nil, badRequest(err)
	}
	return &OperationsOutput{Body: UploadOperationStatusResponseDTO{Operations: out}}, nil
}
