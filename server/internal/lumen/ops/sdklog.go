package ops

import (
	"log/slog"
	"sort"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// sdkLogger is the logger the Lumen SDK receives: a zap logger whose lines go
// to the lumen slog logger (DESIGN 12, amendment 460). Nothing writes through
// a zap encoder.
func sdkLogger(log *slog.Logger) *zap.Logger { return zap.New(slogCore{log: log}) }

// slogCore is a zapcore.Core over a *slog.Logger.
type slogCore struct{ log *slog.Logger }

var _ zapcore.Core = slogCore{}

// Enabled is true for every level: the slog handler filters by its own level.
func (slogCore) Enabled(zapcore.Level) bool { return true }

// With is a core over the logger with the fields as attributes.
func (c slogCore) With(fields []zapcore.Field) zapcore.Core {
	return slogCore{log: c.log.With(attrs(fields)...)}
}

// Check adds the core to the entry.
func (c slogCore) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	return ce.AddCore(e, c)
}

// Write logs the entry's message at the mapped level. The root context is not
// reachable from ops, and the level methods take none.
func (c slogCore) Write(e zapcore.Entry, fields []zapcore.Field) error {
	args := make([]any, 0, 2+2*len(fields))
	if e.LoggerName != "" {
		args = append(args, "logger", e.LoggerName)
	}
	args = append(args, attrs(fields)...)
	switch {
	case e.Level <= zapcore.DebugLevel:
		c.log.Debug(e.Message, args...)
	case e.Level == zapcore.InfoLevel:
		c.log.Info(e.Message, args...)
	case e.Level == zapcore.WarnLevel:
		c.log.Warn(e.Message, args...)
	default:
		c.log.Error(e.Message, args...)
	}
	return nil
}

// Sync has nothing to flush.
func (slogCore) Sync() error { return nil }

// attrs turns zap fields into slog attributes, one per key, each field encoded
// on a fresh map encoder and its keys in sorted order.
func attrs(fields []zapcore.Field) []any {
	var out []any
	for _, f := range fields {
		enc := zapcore.NewMapObjectEncoder()
		f.AddTo(enc)
		keys := make([]string, 0, len(enc.Fields))
		for k := range enc.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, slog.Any(k, enc.Fields[k]))
		}
	}
	return out
}
