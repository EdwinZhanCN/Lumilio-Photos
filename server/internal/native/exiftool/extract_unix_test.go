//go:build unix

package exiftool

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestExtractFileRefusesAFIFO(t *testing.T) {
	e, script := fakeExiftool(t, `printf '[]'`, Options{})
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractFile(dl(), e, fifo, 5, KindPhoto, now); !errors.Is(err, ErrSourceChanged) {
		t.Errorf("a fifo: %v, want %v", err, ErrSourceChanged)
	}
	if _, err := os.Stat(script + ".args"); err == nil {
		t.Fatal("a refused file started the program")
	}
}
