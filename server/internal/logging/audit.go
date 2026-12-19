package logging

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/kernel/cell"
)

const (
	operationsLogName = "operations.log"
	repoErrorLogName  = "error.log"
)

// Audit writes one repository's operations.log and error.log.
type Audit interface {
	Operation(operation string, attrs ...slog.Attr)
	Error(operation string, err error, attrs ...slog.Attr)
}

// AuditProvider hands out one Audit per repository root and owns its files.
type AuditProvider interface {
	ForPath(repoPath string) Audit
	Close() error
}

// NoopAudit drops everything.
func NoopAudit() Audit { return noopAudit{} }

// NoopAuditProvider opens nothing.
func NoopAuditProvider() AuditProvider { return noopProvider{} }

type noopAudit struct{}

func (noopAudit) Operation(string, ...slog.Attr)    {}
func (noopAudit) Error(string, error, ...slog.Attr) {}

type noopProvider struct{}

func (noopProvider) ForPath(string) Audit { return noopAudit{} }
func (noopProvider) Close() error         { return nil }

type provider struct {
	base    *slog.Logger
	logsDir string // slash separated, relative to a repository root
	verbose bool
	cache   *cell.Cell[map[string]*audit]
}

// NewAuditProvider writes each repository's logs under logsDir (slash
// separated, relative to the root; the caller owns the layout). A repository
// whose logs directory does not exist gets the no-op Audit.
func NewAuditProvider(base *slog.Logger, logsDir string, verbose bool) AuditProvider {
	if base == nil {
		base = Discard()
	}
	return &provider{
		base:    base.With("component", "repo_audit"),
		logsDir: logsDir,
		verbose: verbose,
		cache:   cell.New(map[string]*audit{}),
	}
}

func (p *provider) ForPath(repoPath string) Audit {
	if p.logsDir == "" {
		return noopAudit{}
	}
	root, err := filepath.Abs(filepath.Clean(strings.TrimSpace(repoPath)))
	if err != nil {
		return noopAudit{}
	}
	dir := filepath.Join(root, filepath.FromSlash(p.logsDir))
	if _, err := os.Stat(dir); err != nil {
		return noopAudit{}
	}
	if a, ok := cell.Do(p.cache, func(m *map[string]*audit) *audit { return (*m)[root] }), false; a != nil || ok {
		return a
	}
	opsPath := filepath.Join(dir, operationsLogName)
	errPath := filepath.Join(dir, repoErrorLogName)
	for _, path := range []string{opsPath, errPath} {
		if err := ensureFile(path, 0o644); err != nil {
			p.base.Warn("failed to prepare repository log", "repository_path", root, "error", err.Error())
			return noopAudit{}
		}
	}
	floorLvl := slog.LevelInfo
	if p.verbose {
		floorLvl = slog.LevelDebug
	}
	ops, errw := newRollingWriter(opsPath), newRollingWriter(errPath)
	a := &audit{
		root:    root,
		ops:     slog.New(newHandler(ops, "json", floorLvl)),
		errs:    slog.New(newHandler(errw, "json", slog.LevelWarn)),
		writers: []io.Closer{ops, errw},
	}
	res := cell.Do(p.cache, func(m *map[string]*audit) claim {
		if prior, ok := (*m)[root]; ok {
			return claim{prior, false}
		}
		(*m)[root] = a
		return claim{a, true}
	})
	cur := res.a
	if !res.won { // lost a race: keep the first, release ours
		for _, w := range a.writers {
			_ = w.Close()
		}
	}
	return cur
}

// Close closes every cached file and empties the cache; a later ForPath
// reopens.
func (p *provider) Close() error {
	all := cell.Do(p.cache, func(m *map[string]*audit) []*audit {
		out := make([]*audit, 0, len(*m))
		for k, a := range *m {
			out = append(out, a)
			delete(*m, k)
		}
		return out
	})
	var first error
	for _, a := range all {
		for _, w := range a.writers {
			if err := w.Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

type claim struct {
	a   *audit
	won bool
}

func attrArgs(attrs []slog.Attr) []any {
	out := make([]any, len(attrs))
	for i, a := range attrs {
		out[i] = a
	}
	return out
}

type audit struct {
	root    string
	ops     *slog.Logger
	errs    *slog.Logger
	writers []io.Closer
}

func (a *audit) Operation(operation string, attrs ...slog.Attr) {
	all := append([]slog.Attr{
		slog.String("repository_path", a.root),
		slog.String("operation", strings.TrimSpace(operation)),
		slog.String("result", "ok"),
	}, attrs...)
	// The outcome is part of the default trail: Info, whatever verbose says.
	a.ops.Info(operation, attrArgs(all)...)
}

func (a *audit) Error(operation string, err error, attrs ...slog.Attr) {
	all := append([]slog.Attr{
		slog.String("repository_path", a.root),
		slog.String("operation", strings.TrimSpace(operation)),
		slog.String("result", "error"),
	}, attrs...)
	if err != nil {
		all = append(all, slog.String("error", err.Error()))
	}
	a.errs.Warn(operation, attrArgs(all)...)
}

func ensureFile(path string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE, mode)
	if err != nil {
		return err
	}
	return f.Close()
}
