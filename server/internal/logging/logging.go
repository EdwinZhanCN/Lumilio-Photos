// Package logging builds the server's process logs (app.log, error.log, the
// 0600 security.log, console) and the per-repository audit logs.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/native/hostfs"
)

const (
	maxSizeMB       = 50
	maxBackups      = 5
	maxAgeDays      = 14
	compressBackups = true

	appLogName      = "app.log"
	errorLogName    = "error.log"
	securityLogName = "security.log"

	// timeLayout is zap's ISO8601 time encoding, which the legacy files used.
	timeLayout = "2006-01-02T15:04:05.000Z0700"
)

// Runtime owns the process loggers and the rolling files behind them.
type Runtime struct {
	root     *slog.Logger
	security *slog.Logger
	writers  []io.Closer
}

// Open creates the log directory and the loggers. console receives the console
// sink (the process passes os.Stdout); nil discards it.
func Open(cfg config.LoggingConfig, console io.Writer) (*Runtime, error) {
	if strings.TrimSpace(cfg.Level) == "" || strings.TrimSpace(cfg.LogDir) == "" ||
		strings.TrimSpace(cfg.ConsoleFormat) == "" || strings.TrimSpace(cfg.FileFormat) == "" {
		return nil, errors.New("logging config must be complete")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.TrimSpace(cfg.Level))); err != nil {
		return nil, fmt.Errorf("logging level: %w", err)
	}
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		return nil, err
	}
	securityPath := filepath.Join(cfg.LogDir, securityLogName)
	if err := prepareSecurityLog(securityPath); err != nil {
		return nil, fmt.Errorf("prepare security log: %w", err)
	}
	if console == nil {
		console = io.Discard
	}

	app := newRollingWriter(filepath.Join(cfg.LogDir, appLogName))
	errs := newRollingWriter(filepath.Join(cfg.LogDir, errorLogName))
	sec := newRollingWriter(securityPath)

	root := slog.New(multiHandler{
		newHandler(console, cfg.ConsoleFormat, level),
		newHandler(app, cfg.FileFormat, level),
		newHandler(errs, cfg.FileFormat, maxLevel(level, slog.LevelWarn)),
	})
	security := slog.New(newHandler(sec, "json", slog.LevelInfo))
	return &Runtime{
		root:     root,
		security: security,
		writers:  []io.Closer{app, errs, sec},
	}, nil
}

// Logger is the root logger; a nil Runtime yields a discarding one.
func (r *Runtime) Logger() *slog.Logger {
	if r == nil || r.root == nil {
		return Discard()
	}
	return r.root
}

// Named returns the root logger tagged with component.
func (r *Runtime) Named(component string) *slog.Logger {
	component = strings.TrimSpace(component)
	if component == "" {
		return r.Logger()
	}
	return r.Logger().With("component", component)
}

// Security returns a logger isolated to security.log. It is always enabled at
// info and above, whatever level the process logs are configured at. Callers never attach
// secrets other than an explicitly issued temporary password.
func (r *Runtime) Security() *slog.Logger {
	if r == nil || r.security == nil {
		return Discard()
	}
	return r.security.With("component", "security")
}

// Close releases every rolling writer; further logging is discarded by the
// writers' reopen behaviour of lumberjack, so callers close once at shutdown.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	var errs []error
	for _, w := range r.writers {
		if err := w.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	r.writers = nil
	return errors.Join(errs...)
}

// Discard returns a logger that drops everything.
func Discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func maxLevel(a, b slog.Level) slog.Level {
	if a > b {
		return a
	}
	return b
}

func newHandler(w io.Writer, format string, level slog.Level) slog.Handler {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: replaceAttr}
	if strings.ToLower(strings.TrimSpace(format)) == "console" {
		return slog.NewTextHandler(w, opts)
	}
	return slog.NewJSONHandler(w, opts)
}

// replaceAttr gives the files the legacy key names: ts in ISO 8601, a lower
// case level.
func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) != 0 {
		return a
	}
	switch a.Key {
	case slog.TimeKey:
		if t, ok := a.Value.Any().(time.Time); ok {
			return slog.String("ts", t.Format(timeLayout))
		}
	case slog.LevelKey:
		if l, ok := a.Value.Any().(slog.Level); ok {
			return slog.String("level", strings.ToLower(l.String()))
		}
	}
	return a
}

// newRollingWriter returns the concrete writer so that callers can Close it:
// lumberjack holds the file open.
func newRollingWriter(path string) *lumberjack.Logger {
	return &lumberjack.Logger{
		Filename:   path,
		MaxSize:    maxSizeMB,
		MaxBackups: maxBackups,
		MaxAge:     maxAgeDays,
		Compress:   compressBackups,
	}
}

func prepareSecurityLog(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return hostfs.ApplyFileMode(path, 0o600)
}

// multiHandler fans a record out to every sink that enables its level.
type multiHandler []slog.Handler

func (m multiHandler) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range m {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (m multiHandler) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range m {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (m multiHandler) WithAttrs(a []slog.Attr) slog.Handler {
	out := make(multiHandler, len(m))
	for i, h := range m {
		out[i] = h.WithAttrs(a)
	}
	return out
}

func (m multiHandler) WithGroup(name string) slog.Handler {
	out := make(multiHandler, len(m))
	for i, h := range m {
		out[i] = h.WithGroup(name)
	}
	return out
}
