// Package http is the HTTP edge of the catalog backups: the list, the forced
// backup, the download and the deletion of a snapshot, its restore and the
// restore operation's record, registered through huma as the old server
// registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/system/backup.go, backup_types.go). huma has already
// checked the gates of gates.tsv (an initialized server's administrator); a
// handler maps what it is given to internal/backup/ops and the answers to the
// contract's DTOs. Every file name goes through Ops.ResolvePath, which takes
// only a snapshot name: a path cannot be named.
package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// Ops is what the routes ask of the unit.
type Ops interface {
	List() ([]ops.Entry, error)
	Trigger(dl wait.Deadline) error
	ResolvePath(name string) (string, error)
	Delete(name string) error
	Restore(dl wait.Deadline, name string) (backup.Operation, error)
	Restart(op string) error
	Latest() (backup.Operation, error)
	Operation(op string) (backup.Operation, error)
}

var _ Ops = (*ops.Service)(nil)

var settingsTags = []string{"settings"}

// BackupEntryDTO is the contract's BackupEntryDTO.
type BackupEntryDTO struct {
	Name          string    `json:"name" example:"20260711T020000.000000Z-library.sqlite3"`
	SizeBytes     int64     `json:"size_bytes" example:"1048576"`
	CreatedAt     time.Time `json:"created_at"`
	AppVersion    string    `json:"app_version" example:"1.2.3"`
	SQLiteVersion string    `json:"sqlite_version" example:"3.50.4"`
	RestorePoint  bool      `json:"restore_point"`
}

// BackupListDTO is the contract's BackupListDTO.
type BackupListDTO struct {
	Backups []BackupEntryDTO `json:"backups"`
}

// ProblemReferenceDTO is a Problem reference: here always
// backup/restore-failed's (legacy: api/problem/problem.go:483-495).
type ProblemReferenceDTO struct {
	Type      string `json:"type"`
	Instance  string `json:"instance"`
	Retryable bool   `json:"retryable"`
}

// Schema documents the reference as the contract's ProblemReference union.
func (ProblemReferenceDTO) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Ref: "#/components/schemas/ProblemReference"}
}

// RestoreOperationDTO is the contract's RestoreOperationDTO.
type RestoreOperationDTO struct {
	ID           string               `json:"id" example:"d62cbbf3-f564-458b-86ca-0f6d10fcd8d4"`
	BackupName   string               `json:"backup_name" example:"20260711T020000.000000Z-library.sqlite3"`
	Status       string               `json:"status" enum:"staged,restart_requested,installing,verifying,completed,rolling_back,rolled_back,failed"`
	Problem      *ProblemReferenceDTO `json:"problem,omitempty"`
	RestorePoint string               `json:"restore_point,omitempty"`
	RequestedAt  time.Time            `json:"requested_at"`
	UpdatedAt    time.Time            `json:"updated_at"`
	CompletedAt  *time.Time           `json:"completed_at,omitempty"`
}

func listDTO(entries []ops.Entry) BackupListDTO {
	out := BackupListDTO{Backups: make([]BackupEntryDTO, 0, len(entries))}
	for _, e := range entries {
		out.Backups = append(out.Backups, BackupEntryDTO{Name: e.Name, SizeBytes: e.SizeBytes, CreatedAt: e.CreatedAt,
			AppVersion: e.AppVersion, SQLiteVersion: e.SQLiteVersion, RestorePoint: e.RestorePoint})
	}
	return out
}

// operationDTO is the record; a failed or rolled-back restore names its
// Problem (legacy: backup_types.go:55-74; U11).
func operationDTO(o backup.Operation) RestoreOperationDTO {
	var ref *ProblemReferenceDTO
	if o.Status == backup.OperationFailed || o.Status == backup.OperationRolledBack {
		row, _ := problem.Lookup(problem.BackupRestoreFailed)
		ref = &ProblemReferenceDTO{Type: row.Type, Instance: problem.StableInstance(problem.BackupRestoreFailed, o.ID)}
	}
	return RestoreOperationDTO{ID: o.ID, BackupName: o.BackupName, Status: string(o.Status), Problem: ref,
		RestorePoint: o.RestorePoint, RequestedAt: o.RequestedAt, UpdatedAt: o.UpdatedAt, CompletedAt: o.CompletedAt}
}

// BackupNamePath is the {name} of a snapshot route.
type BackupNamePath struct {
	Name string `path:"name" doc:"Backup file name"`
}

// RestoreOperationPath is the {id} of an operation route.
type RestoreOperationPath struct {
	ID string `path:"id" doc:"Restore operation ID"`
}

type listOutput struct{ Body BackupListDTO }

type messageOutput struct{ Body dto.SuccessResponse }

type operationOutput struct{ Body RestoreOperationDTO }

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register registers the seven operations in the old order (legacy:
// backup.go:38-210). log receives the failure of a restart asked after a
// restore's answer was sent.
func Register(api *httpapi.API, o Ops, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/settings/backups",
		Summary:     "List database backups",
		Description: "List SQLite snapshots (routine backups and restore points), newest first.",
		Tags:        settingsTags, Access: httpapi.Read,
		Success:  "Backups listed successfully",
		Problems: []httpapi.Problem{documented(401, "Unauthorized"), documented(500, "Internal server error")},
	}, func(_ *httpapi.Call, _ *struct{}) (*listOutput, error) {
		entries, err := o.List()
		if err != nil {
			return nil, err
		}
		return &listOutput{Body: listDTO(entries)}, nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/settings/backups",
		Summary:     "Create a database backup now",
		Description: "Enqueue an immediate SQLite snapshot; it appears in the list when the job finishes.",
		Tags:        settingsTags, Access: httpapi.Write,
		Status: nethttp.StatusAccepted, Success: "Backup enqueued",
		Problems: []httpapi.Problem{documented(401, "Unauthorized"), documented(500, "Internal server error")},
	}, func(c *httpapi.Call, _ *struct{}) (*messageOutput, error) {
		if err := o.Trigger(c.Deadline(wait.WriteForeground)); err != nil {
			return nil, err
		}
		return &messageOutput{Body: dto.SuccessResponse{Message: "backup enqueued"}}, nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/settings/backups/{name}/download",
		Summary:     "Download a database backup",
		Description: "Download one standalone SQLite snapshot.",
		Tags:        settingsTags, Access: httpapi.Read,
		Success: "Backup file", Stream: []string{"application/octet-stream"},
		Problems: []httpapi.Problem{documented(400, "Invalid backup name"), documented(401, "Unauthorized"), documented(404, "Backup not found")},
	}, func(_ *httpapi.Call, in *BackupNamePath) (*huma.StreamResponse, error) {
		path, err := o.ResolvePath(in.Name)
		if err != nil {
			return nil, problem.Refuse(problem.AboutBadRequest, err)
		}
		name := in.Name
		return httpapi.Stream(func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.Header().Set("Content-Disposition", attachmentDisposition(name))
			nethttp.ServeFile(w, r, path)
		}), nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodDelete, Path: "/api/v1/settings/backups/{name}",
		Summary:     "Delete a database backup",
		Description: "Delete one SQLite snapshot and its manifest from the backups directory.",
		Tags:        settingsTags, Access: httpapi.Write,
		Success: "Backup deleted",
		Problems: []httpapi.Problem{documented(400, "Invalid backup name"), documented(401, "Unauthorized"),
			documented(404, "Backup not found"), documented(500, "Internal server error")},
	}, func(_ *httpapi.Call, in *BackupNamePath) (*messageOutput, error) {
		if err := o.Delete(in.Name); err != nil {
			switch {
			case errors.Is(err, backup.ErrInvalidName):
				return nil, problem.Refuse(problem.AboutBadRequest, err)
			case errors.Is(err, ops.ErrNoBackup):
				return nil, problem.Refuse(problem.BackupNameUnknown, err)
			}
			return nil, err
		}
		return &messageOutput{Body: dto.SuccessResponse{Message: "backup deleted"}}, nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodPost, Path: "/api/v1/settings/backups/{name}/restore",
		Summary:     "Restore a database backup",
		Description: "Validate and stage the named SQLite snapshot. The accepted operation continues across a runtime restart; poll the returned operation ID for completion or rollback.",
		Tags:        settingsTags, Access: httpapi.Write,
		Status: nethttp.StatusAccepted, Success: "Restore accepted", StreamJSON: RestoreOperationDTO{},
		Problems: []httpapi.Problem{documented(400, "Invalid backup name"), documented(401, "Unauthorized"),
			documented(404, "Backup not found"), documented(409, "Another restore is already in progress"),
			documented(500, "Restore could not be staged")},
	}, func(c *httpapi.Call, in *BackupNamePath) (*huma.StreamResponse, error) {
		// TODO(port): the old restore ran on the request's context with no
		// bound; the validation reads the whole snapshot as a backup job does.
		op, err := o.Restore(c.Deadline(wait.DeliveryBackup), in.Name)
		if err != nil {
			switch {
			case errors.Is(err, backup.ErrInvalidName):
				return nil, problem.Refuse(problem.AboutBadRequest, err)
			case errors.Is(err, ops.ErrNoBackup):
				return nil, problem.Refuse(problem.BackupNameUnknown, err)
			case errors.Is(err, backup.ErrRestoreInProgress):
				return nil, problem.Refuse(problem.AboutConflict, err)
			}
			return nil, err
		}
		// The record is flushed before the generation begins to drain, so
		// the client always learns the operation it polls.
		return httpapi.JSONStream(nethttp.StatusAccepted, operationDTO(op), func() {
			if err := o.Restart(op.ID); err != nil {
				log.Error("failed to restart into restore operation", "operation", op.ID, "err", err)
			}
		}), nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/settings/backup-restores/latest",
		Summary:     "Get latest database restore operation",
		Description: "Return the latest durable restore receipt, if one exists.",
		Tags:        settingsTags, Access: httpapi.Read,
		Success: "Latest restore operation",
		Problems: []httpapi.Problem{documented(401, "Unauthorized"), documented(404, "No restore operation exists"),
			documented(500, "Restore operation could not be read")},
	}, func(_ *httpapi.Call, _ *struct{}) (*operationOutput, error) {
		op, err := o.Latest()
		if err != nil {
			return nil, readFailure(err)
		}
		return &operationOutput{Body: operationDTO(op)}, nil
	})

	httpapi.Register(api, httpapi.Operation{
		Method: nethttp.MethodGet, Path: "/api/v1/settings/backup-restores/{id}",
		Summary:     "Get database restore operation",
		Description: "Return the latest durable phase for an accepted restore operation, including completion or successful rollback after a runtime restart.",
		Tags:        settingsTags, Access: httpapi.Read,
		Success: "Restore operation",
		Problems: []httpapi.Problem{documented(401, "Unauthorized"), documented(404, "Restore operation not found"),
			documented(500, "Restore operation could not be read")},
	}, func(_ *httpapi.Call, in *RestoreOperationPath) (*operationOutput, error) {
		op, err := o.Operation(in.ID)
		if err != nil {
			return nil, readFailure(err)
		}
		return &operationOutput{Body: operationDTO(op)}, nil
	})
}

// readFailure is the 404 of a record that does not exist (legacy:
// restoreReadFailure, backup.go:212-218), an id that is not one included; any
// other error is a 500.
func readFailure(err error) error {
	switch {
	case errors.Is(err, ops.ErrNoOperation):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, ops.ErrInvalidOperationID):
		return problem.Refuse(problem.BackupRestoreIDInvalid, err)
	}
	return err
}

// attachmentDisposition names a download as gin's FileAttachment did: a
// quoted ASCII file name, or the RFC 5987 form for any other (legacy:
// backup.go:220-230).
func attachmentDisposition(name string) string {
	for _, r := range name {
		if r > 0x7f {
			return `attachment; filename*=UTF-8''` + url.QueryEscape(name)
		}
	}
	return `attachment; filename="` + quoteEscaper.Replace(name) + `"`
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
