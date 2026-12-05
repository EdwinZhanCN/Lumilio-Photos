package httpx

import (
	"context"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
)

// BearerAuth is the security scheme of an operation behind [Auth].
const BearerAuth = "BearerAuth"

// problemResponseRef is the Problem union every declared error response
// documents; the spec export narrows it where an operation's Problems are
// an exact subset.
const problemResponseRef = "#/components/schemas/ProblemResponse"

// Operation describes one operation: its route, documentation, guards,
// success response, and error responses.
type Operation struct {
	Method      string
	Path        string
	Summary     string
	Description string
	Tags        []string
	// Guards run in front of the handler, in order.
	Guards []Guard
	// Status is the success status; zero means 200.
	Status int
	// Success describes the success response; empty means the status text.
	Success string
	// Stream lists the media types of a success body the operation writes
	// itself ([Stream]); each is documented as a binary string.
	Stream []string
	// StreamJSON documents the success body of a [JSONStream] as the JSON
	// schema of this value's type.
	StreamJSON any
	// Responses are further documented responses that carry no body, such
	// as a redirect.
	Responses []Response
	// Request documents a request body the operation reads itself through
	// [RequestBody], such as a multipart upload; Huma derives no schema
	// from it and never reads it.
	Request *huma.RequestBody
	// Problems are the documented error responses.
	Problems []Problem
	// MaxBodyBytes and BodyReadTimeout limit the request body; zero or -1
	// means no limit, as before Huma, rather than Huma's 1 MiB and 5 s
	// defaults. MaxBodyBytes also limits a body read through [RequestBody].
	MaxBodyBytes    int64
	BodyReadTimeout time.Duration
	// SkipValidateBody decodes the JSON body without checking it against its
	// schema, as gin's binding did, for a shared gin-era request type whose
	// accepted JSON is wider than its schema (a legacy field, a date without
	// a time). The operation validates the decoded request itself.
	SkipValidateBody bool
}

// Problem is one documented error response: an RFC 9457 Problem with the
// status and a description of when it is answered.
type Problem struct {
	Status      int
	Description string
}

// Response is one documented response without a body.
type Response struct {
	Status      int
	Description string
}

// Register adds op with handler to api. An error the handler returns that
// [Fail] did not raise is answered with the about:blank 500 and logged with
// the request.
func Register[I, O any](api huma.API, op Operation, handler func(context.Context, *I) (*O, error)) {
	operation := op.huma()
	if op.StreamJSON != nil {
		schema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(op.StreamJSON), true, "")
		operation.Responses[strconv.Itoa(operation.DefaultStatus)].Content = map[string]*huma.MediaType{
			"application/json": {Schema: schema},
		}
	}
	huma.Register(api, operation, func(ctx context.Context, input *I) (*O, error) {
		output, err := handler(ctx, input)
		if err != nil {
			return nil, answer(ctx, err)
		}
		return output, nil
	})
	if op.Request != nil {
		// Documented only once registered: a request body Huma knows of
		// before registration is one it reads.
		registered(api, op.Method, op.Path).RequestBody = op.Request
	}
}

// registered returns the documented operation of method and path.
func registered(api huma.API, method, path string) *huma.Operation {
	item := api.OpenAPI().Paths[path]
	operations := map[string]*huma.Operation{
		http.MethodGet: item.Get, http.MethodHead: item.Head, http.MethodPost: item.Post,
		http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
	}
	return operations[method]
}

func (op Operation) huma() huma.Operation {
	status := op.Status
	if status == 0 {
		status = http.StatusOK
	}
	success := &huma.Response{Description: op.Success}
	if len(op.Stream) > 0 {
		success.Content = make(map[string]*huma.MediaType, len(op.Stream))
		for _, mediaType := range op.Stream {
			success.Content[mediaType] = &huma.MediaType{Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}
		}
	}
	responses := map[string]*huma.Response{strconv.Itoa(status): success}
	for _, declared := range op.Responses {
		responses[strconv.Itoa(declared.Status)] = &huma.Response{Description: declared.Description}
	}
	for _, declared := range op.Problems {
		responses[strconv.Itoa(declared.Status)] = &huma.Response{
			Description: declared.Description,
			Content: map[string]*huma.MediaType{
				problem.MediaType: {Schema: &huma.Schema{Ref: problemResponseRef}},
			},
		}
	}
	operation := huma.Operation{
		Method:           op.Method,
		Path:             op.Path,
		Summary:          op.Summary,
		Description:      op.Description,
		Tags:             op.Tags,
		DefaultStatus:    status,
		Responses:        responses,
		MaxBodyBytes:     -1,
		BodyReadTimeout:  -1,
		SkipValidateBody: op.SkipValidateBody,
		Metadata:         map[string]any{guardsMetadataKey: append([]Guard(nil), op.Guards...)},
	}
	if op.MaxBodyBytes > 0 {
		operation.MaxBodyBytes = op.MaxBodyBytes
	}
	if op.BodyReadTimeout > 0 {
		operation.BodyReadTimeout = op.BodyReadTimeout
	}
	for _, guard := range op.Guards {
		if guard == Auth {
			operation.Security = []map[string][]string{{BearerAuth: {}}}
			break
		}
	}
	return operation
}

// Guards returns the guards an operation registered through [Register]
// runs, in order.
func Guards(op *huma.Operation) []Guard {
	guards, _ := op.Metadata[guardsMetadataKey].([]Guard)
	return guards
}
