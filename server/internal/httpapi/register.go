package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
)

// Operation describes one operation: its route, documentation, success
// response and error responses (legacy: server/internal/api/httpx/operation.go:22-66),
// and its Access (DESIGN 9.3). It has no guards and no SkipValidateBody:
// Register takes both from gates.tsv and skip-validate-body.tsv by method and
// path (DESIGN 9.1).
type Operation struct {
	// Method and Path are exactly the contract's.
	Method      string
	Path        string
	Summary     string
	Description string
	Tags        []string
	// Access is Read or Write. GET and HEAD are Read unless read-writes.tsv
	// lists them.
	Access Access
	// Status is the success status; zero means 200.
	Status int
	// Success describes the success response; empty means the status text.
	Success string
	// Stream lists the media types of a success body the operation writes
	// itself (Stream, EventStream); each is documented as a binary string.
	Stream []string
	// StreamJSON documents the success body of a JSONStream as the JSON
	// schema of this value's type.
	StreamJSON any
	// Responses are further documented responses that carry no body, such
	// as a redirect.
	Responses []Response
	// Request documents a request body the operation reads itself through
	// Call.R, such as a multipart upload; huma derives no schema from it and
	// never reads it.
	Request *huma.RequestBody
	// Problems are the documented error responses.
	Problems []Problem
	// MaxBodyBytes limits the request body: 0 is DefaultMaxBodyBytes, a
	// positive value is that limit, and -1 is no limit, which Register allows
	// only for the operations of unboundedBodies (DESIGN 9.1, amendment 566).
	// It also limits a body read through Call.R.
	MaxBodyBytes int64
	// BodyReadTimeout is the whole-body read deadline of a body huma reads:
	// 0 is DefaultBodyReadTimeout and a positive value replaces it; Register
	// refuses a negative one. It is the bound of bodyEdge's meter, under
	// its stall rule. A body the operation reads itself (Request set) has the
	// stall rule alone, never a whole-body deadline, and Register refuses any
	// value but 0 there (DESIGN 9.1, amendments 569 and 570).
	BodyReadTimeout time.Duration
}

// DefaultMaxBodyBytes is the limit of a request body when an operation sets
// none: huma refuses a body that reaches it with about/request-entity-too-large
// (413) before validation (DESIGN 9.1, amendment 566).
//
// TODO(port): amendment 566 (B-566c): the old transport set no body limit
// (legacy: server/internal/api/httpx/operation.go:144-151); no recording
// sends a JSON body near 8 MiB.
const DefaultMaxBodyBytes int64 = 8 << 20

// unboundedBodies are the operations that may set MaxBodyBytes -1: a signed-in
// upload of any size (DESIGN 9.1, amendment 566). The set is closed: Register
// refuses -1 on any other. An unbounded body is read only for a signed-in
// caller: Register marks the binding of each of these operations, from this
// set alone and never from an Operation, and admitCall answers a Call with no
// Principal there with RequirePrincipal's refusal, 401
// auth/authentication-required, before huma's handler, so not one byte of an
// anonymous body is read (amendment 571, B-566b).
var unboundedBodies = map[string]bool{
	"POST /api/v1/assets":       true,
	"POST /api/v1/assets/batch": true,
}

// bodyLimit is the limit Register applies for op's MaxBodyBytes: the default
// for 0, the value when positive, and 0 (no limit) for -1.
func bodyLimit(maxBodyBytes int64) int64 {
	switch {
	case maxBodyBytes == 0:
		return DefaultMaxBodyBytes
	case maxBodyBytes > 0:
		return maxBodyBytes
	default:
		return 0
	}
}

// bodyReadTimeout is the BodyReadTimeout huma is handed (DESIGN 9.1,
// amendments 569 and 570): -1 for a body the operation reads itself, as huma
// reads none of it (bodyEdge's stall rule alone bounds it); otherwise the
// whole-body deadline, DefaultBodyReadTimeout for 0. huma sets it, through
// meterWriter, as the meter's bound before its read and clears it after a
// whole read (huma v2.39.1 huma.go:1013-1031, :1123-1125).
func bodyReadTimeout(d time.Duration, ownBody bool) time.Duration {
	switch {
	case ownBody:
		return -1
	case d == 0:
		return DefaultBodyReadTimeout
	default:
		return d
	}
}

// Problem is one documented error response: an RFC 9457 Problem with the
// status and a description of when it is answered (legacy:
// server/internal/api/httpx/operation.go:68-73).
type Problem struct {
	Status      int
	Description string
}

// Response is one documented response without a body (legacy:
// server/internal/api/httpx/operation.go:75-79).
type Response struct {
	Status      int
	Description string
}

// problemResponseRef is the Problem union every declared error response
// documents; Finish narrows it where an operation's Problems are an exact
// subset (legacy: server/internal/api/httpx/operation.go:17-20).
const problemResponseRef = schemaRefPrefix + "ProblemResponse"

// Register adds op with handler h to api (legacy:
// server/internal/api/httpx/operation.go:83-104). The gate of op's method and
// path is gates.tsv's, and the body is checked unless skip-validate-body.tsv
// lists the operation. A body that embeds Confirmed is refused without
// `confirm: true` before h runs (INV-08). An error h returns is answered as
// DESIGN 9.4 says: a problem.Refusal as its row, anything else as
// about/internal-server-error with the error as the logged cause; once h has
// started its answer, an error can only be logged.
//
// An operation that is not the contract's, is registered twice, has no
// handler or no access, or is a read with Access Write that read-writes.tsv
// does not list is not registered: api records the refusal, and Bind and
// Err report it.
func Register[I, O any](api *API, op Operation, h func(c *Call, in *I) (*O, error)) {
	key := op.Method + " " + op.Path
	idx, err := contractIndex()
	if err != nil {
		api.fail(err)
		return
	}
	cop, ok := idx[key]
	switch {
	case !ok:
		api.fail(fmt.Errorf("operation %s is not an operation of the contract", key))
		return
	case api.ops[key] != nil:
		api.fail(fmt.Errorf("two operations claim %s", key))
		return
	case h == nil:
		api.fail(fmt.Errorf("operation %s has no handler", key))
		return
	case op.Access != Read && op.Access != Write:
		api.fail(fmt.Errorf("operation %s has no access", key))
		return
	case op.Access == Write && (op.Method == http.MethodGet || op.Method == http.MethodHead) && !loadedReadWrites[key]:
		api.fail(fmt.Errorf("operation %s is a read with Access Write, which read-writes.tsv does not list", key))
		return
	case op.MaxBodyBytes < -1:
		api.fail(fmt.Errorf("operation %s has MaxBodyBytes %d; it is 0, positive or -1", key, op.MaxBodyBytes))
		return
	case op.MaxBodyBytes == -1 && !unboundedBodies[key]:
		api.fail(fmt.Errorf("operation %s has no body limit, which only the operations of unboundedBodies may have", key))
		return
	case op.BodyReadTimeout < 0:
		api.fail(fmt.Errorf("operation %s has BodyReadTimeout %v; every body is read under a deadline, so it is 0 or positive", key, op.BodyReadTimeout))
		return
	case op.BodyReadTimeout != 0 && op.Request != nil:
		api.fail(fmt.Errorf("operation %s has BodyReadTimeout %v with Request; a body the operation reads itself has the stall rule alone, so it is 0", key, op.BodyReadTimeout))
		return
	}
	if loadedSkipErr != nil {
		api.fail(loadedSkipErr)
		return
	}
	b := &binding{
		key:          key,
		gate:         append([]Guard(nil), cop.Gate...),
		access:       op.Access,
		stream:       cop.Stream,
		ownBody:      op.Request != nil,
		maxBody:      bodyLimit(op.MaxBodyBytes),
		signedInOnly: unboundedBodies[key],
	}
	operation := op.huma(b, loadedSkip[key])
	defer func() {
		if p := recover(); p != nil {
			api.fail(fmt.Errorf("operation %s: huma refuses its registration: %v", key, p))
		}
	}()
	if op.StreamJSON != nil {
		streamSchema := api.huma.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(op.StreamJSON), true, "")
		operation.Responses[strconv.Itoa(operation.DefaultStatus)].Content = map[string]*huma.MediaType{
			"application/json": {Schema: streamSchema},
		}
	}
	huma.Register(api.huma, operation, func(ctx context.Context, in *I) (*O, error) {
		return handle(ctx, in, h)
	})
	if op.Request != nil {
		// Documented only once registered: a request body huma knows of
		// before registration is one it reads (legacy: operation.go:98-102).
		if registered := registeredOperation(api.huma.OpenAPI(), op.Method, op.Path); registered != nil {
			registered.RequestBody = op.Request
		}
	}
	api.ops[key] = b
	api.order = append(api.order, key)
}

// handle runs h for one request: the Confirmed check, then h, then the
// answer of its error.
func handle[I, O any](ctx context.Context, in *I, h func(c *Call, in *I) (*O, error)) (*O, error) {
	c := callOf(ctx)
	if c == nil {
		// Only an API whose adapter did not build the Call reaches here.
		return nil, raise(ctx, problem.Refuse(problem.AboutInternalServerError, errors.New("httpapi: the request has no call")))
	}
	if !bodyConfirmed(in) {
		return nil, raise(ctx, BadRequest(errors.New("confirm must be true")))
	}
	out, err := h(c, in)
	if err == nil {
		return out, nil
	}
	if started(c.W) {
		// The answer has started; it can only be logged.
		if st := stateOf(ctx); st != nil {
			st.problem = &problemRecord{cause: err}
		}
		return nil, nil
	}
	return nil, raise(ctx, err)
}

// bodyConfirmed reports whether the Body of an input, when it embeds
// Confirmed, carries `confirm: true` (legacy: server/internal/api/httpx's
// Decode, INV-08). An absent optional body is not refused here.
func bodyConfirmed(in any) bool {
	v := reflect.ValueOf(in)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return true
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return true
	}
	f := v.FieldByName("Body")
	for f.IsValid() && f.Kind() == reflect.Pointer {
		if f.IsNil() {
			return true
		}
		f = f.Elem()
	}
	if !f.IsValid() || !f.CanInterface() {
		return true
	}
	if cf, ok := f.Interface().(confirmer); ok {
		return cf.confirmed()
	}
	return true
}

// started reports whether an answer has reached the writer: gin's writer
// knows; any other is taken as not started.
func started(w http.ResponseWriter) bool {
	if ww, ok := w.(interface{ Written() bool }); ok {
		return ww.Written()
	}
	return false
}

// registeredOperation is the documented operation of method and path (legacy:
// server/internal/api/httpx/operation.go:106-114).
func registeredOperation(openapi *huma.OpenAPI, method, path string) *huma.Operation {
	item := openapi.Paths[path]
	if item == nil {
		return nil
	}
	operations := map[string]*huma.Operation{
		http.MethodGet: item.Get, http.MethodHead: item.Head, http.MethodPost: item.Post,
		http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
	}
	return operations[method]
}

// huma is the huma operation of op (legacy:
// server/internal/api/httpx/operation.go:116-158): its gate's User guard is
// the BearerAuth requirement, and its binding rides in its metadata, which
// the document does not show.
func (op Operation) huma(b *binding, skipValidateBody bool) huma.Operation {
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
		SkipValidateBody: skipValidateBody,
		Metadata:         map[string]any{bindingKey: b},
	}
	if b.maxBody > 0 {
		operation.MaxBodyBytes = b.maxBody
	}
	operation.BodyReadTimeout = bodyReadTimeout(op.BodyReadTimeout, b.ownBody)
	for _, g := range b.gate {
		if g == User {
			operation.Security = []map[string][]string{{bearerAuth: {}}}
			break
		}
	}
	return operation
}
