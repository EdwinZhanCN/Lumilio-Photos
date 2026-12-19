package logging

import (
	"context"
	"log/slog"
	"time"
)

// Request is one finished HTTP request as the request log records it. It holds
// no header or body: the path is the route's concrete path without the query.
type Request struct {
	Method   string
	Path     string
	Status   int
	Bytes    int64
	Duration time.Duration
	// RequestID correlates the line with a Problem's instance; empty if none.
	RequestID string
	// Cause is the internal error behind a failure status. It goes to the log
	// and never to the client (DESIGN 6, Problem encoding).
	Cause error
	// ProblemCode, ProblemType and ProblemInstance identify the Problem row
	// sent to the client (DESIGN 9.4); each is logged only when set.
	ProblemCode     string
	ProblemType     string
	ProblemInstance string
}

// LogRequest writes the line for a failed request, as the legacy router did:
// nothing below 400, "http request rejected" at warn for 4xx and "http request
// failed" at error for 5xx.
func LogRequest(ctx context.Context, l *slog.Logger, q Request) {
	if l == nil {
		return
	}
	if q.Status < 400 {
		return
	}
	level, msg := slog.LevelWarn, "http request rejected"
	if q.Status >= 500 {
		level, msg = slog.LevelError, "http request failed"
	}
	attrs := []slog.Attr{
		slog.String("method", q.Method),
		slog.String("path", q.Path),
		slog.Int("status", q.Status),
		slog.Int64("bytes", q.Bytes),
		slog.Float64("duration_ms", float64(q.Duration)/float64(time.Millisecond)),
	}
	if q.RequestID != "" {
		attrs = append(attrs, slog.String("request_id", q.RequestID))
	}
	if q.ProblemCode != "" {
		attrs = append(attrs, slog.String("problem_code", q.ProblemCode))
	}
	if q.ProblemType != "" {
		attrs = append(attrs, slog.String("problem_type", q.ProblemType))
	}
	if q.ProblemInstance != "" {
		attrs = append(attrs, slog.String("problem_instance", q.ProblemInstance))
	}
	if q.Cause != nil {
		attrs = append(attrs, slog.String("error", q.Cause.Error()))
	}
	l.LogAttrs(ctx, level, msg, attrs...)
}
