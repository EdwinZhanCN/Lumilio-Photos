package logging

import (
	"log"
	"log/slog"
)

// RedirectStandardLog sends the standard library's default logger to l at
// info level and returns the function that restores it.
func RedirectStandardLog(l *slog.Logger) func() {
	if l == nil {
		l = Discard()
	}
	prevW, prevF, prevP := log.Writer(), log.Flags(), log.Prefix()
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(slog.NewLogLogger(l.With("component", "stdlib").Handler(), slog.LevelInfo).Writer())
	return func() {
		log.SetOutput(prevW)
		log.SetFlags(prevF)
		log.SetPrefix(prevP)
	}
}
