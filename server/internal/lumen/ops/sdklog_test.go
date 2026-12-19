package ops

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"

	"go.uber.org/zap"
)

type record struct {
	level slog.Level
	msg   string
	attrs []slog.Attr
}

// recorder is a slog.Handler that keeps every record, including those of
// loggers derived with With (the tests log from one goroutine).
type recorder struct {
	out  *[]record
	with []slog.Attr
}

func newRecorder() *recorder { return &recorder{out: new([]record)} }

func (r *recorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *recorder) Handle(_ context.Context, rec slog.Record) error {
	as := append([]slog.Attr(nil), r.with...)
	rec.Attrs(func(a slog.Attr) bool { as = append(as, a); return true })
	*r.out = append(*r.out, record{rec.Level, rec.Message, as})
	return nil
}
func (r *recorder) WithAttrs(as []slog.Attr) slog.Handler {
	return &recorder{out: r.out, with: append(append([]slog.Attr(nil), r.with...), as...)}
}
func (r *recorder) WithGroup(string) slog.Handler { return r }

func keyVals(as []slog.Attr) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Key)
	}
	return out
}

func TestSDKLoggerLevelsAndMessage(t *testing.T) {
	h := newRecorder()
	l := sdkLogger(slog.New(h))
	l.Debug("d")
	l.Info("i")
	l.Warn("w")
	l.Error("e")
	l.DPanic("dp") // above Warn: Error
	want := []record{
		{slog.LevelDebug, "d", nil}, {slog.LevelInfo, "i", nil}, {slog.LevelWarn, "w", nil},
		{slog.LevelError, "e", nil}, {slog.LevelError, "dp", nil},
	}
	if !reflect.DeepEqual(*h.out, want) {
		t.Fatalf("records = %+v", *h.out)
	}
}

func TestSDKLoggerNameWithAndFields(t *testing.T) {
	h := newRecorder()
	l := sdkLogger(slog.New(h)).Named("discovery").With(zap.String("source", "mdns"))
	l.Warn("scan failed", zap.Int("n", 3), zap.Error(errors.New("boom")), zap.Strings("addrs", []string{"a", "b"}))
	if len(*h.out) != 1 {
		t.Fatalf("records = %+v", *h.out)
	}
	r := (*h.out)[0]
	if r.level != slog.LevelWarn || r.msg != "scan failed" {
		t.Fatalf("record = %+v", r)
	}
	if got, want := keyVals(r.attrs), []string{"source", "logger", "n", "error", "addrs"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	byKey := map[string]any{}
	for _, a := range r.attrs {
		byKey[a.Key] = a.Value.Any()
	}
	if byKey["source"] != "mdns" || byKey["logger"] != "discovery" || byKey["error"] != "boom" {
		t.Fatalf("attrs = %v", byKey)
	}
	if n, ok := byKey["n"].(int64); !ok || n != 3 {
		t.Fatalf("n = %#v", byKey["n"])
	}
	if got := byKey["addrs"]; !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Fatalf("addrs = %#v", got)
	}
}

func TestSDKLoggerUnnamedHasNoLoggerAttr(t *testing.T) {
	h := newRecorder()
	sdkLogger(slog.New(h)).Info("x", zap.String("k", "v"))
	if got := keyVals((*h.out)[0].attrs); !reflect.DeepEqual(got, []string{"k"}) {
		t.Fatalf("keys = %v", got)
	}
}
