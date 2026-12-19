package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// The two periods of the stream (legacy: uploads.streamOperations): the
// receipts are read every 500 ms and a heartbeat goes out every 15 s.
const (
	pollEvery      = 500 * time.Millisecond
	heartbeatEvery = 15 * time.Second
)

// operationsStream is the receipts' event stream: an `operations` event with
// the state of the requested receipts every poll, a `done` event with the last
// one once every requested receipt is terminal, a `heartbeat` every 15 s, and an
// `error` event with a Problem reference when the receipts cannot be read. It
// ends when the client leaves or the generation's shutdown begins (DESIGN 9.5).
func operationsStream(svc Reads, c *httpapi.Call, in *OperationsInput) (*huma.StreamResponse, error) {
	ids, err := parseReceiptIDs(in.ReceiptIDs)
	if err != nil {
		return nil, badRequest(err)
	}
	return httpapi.EventStream(func(_ *nethttp.Request, send func(event string, v any) bool) {
		var tick wait.Signal
		w := tick.Waiter()
		beat := c.Read.Clock.Now()
		for {
			list, err := statuses(svc, c, ids)
			if err != nil {
				send("error", referenceOf(true, ""))
				return
			}
			resp := UploadOperationStatusResponseDTO{Operations: list}
			if !send("operations", resp) {
				return
			}
			if allTerminal(ids, list) {
				send("done", resp)
				return
			}
			now := c.Read.Clock.Now()
			if err := w.Wait(c.Deadline(wait.StreamIdle).Until(now.Add(pollEvery))); !errors.Is(err, wait.ErrTimeout) {
				return
			}
			if now = c.Read.Clock.Now(); now.Sub(beat) >= heartbeatEvery {
				beat = now
				if !send("heartbeat", map[string]int64{"timestamp": now.Unix()}) {
					return
				}
			}
		}
	}), nil
}

// allTerminal is true only when every requested receipt is present and
// terminal: a set the owner filter shortened must not end the stream early.
func allTerminal(requested []id.ID, list []UploadOperationStatusDTO) bool {
	if len(requested) == 0 {
		return false
	}
	byID := make(map[string]UploadOperationStatusDTO, len(list))
	for _, s := range list {
		byID[s.ReceiptID] = s
	}
	for _, rid := range requested {
		if s, ok := byID[rid.String()]; !ok || !s.Terminal {
			return false
		}
	}
	return true
}
