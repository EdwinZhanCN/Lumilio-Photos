package mdns

import (
	"errors"
	"os"
	"testing"
	"time"
)

// The real socket shares the port with another of its kind, as it does with a
// responder of the system, and Interrupt ends a Read whenever it comes.
func TestSocketSharesThePortAndIsInterrupted(t *testing.T) {
	var sockets []socket
	for range 2 {
		s, err := openSocket()
		if err != nil {
			t.Fatal(err)
		}
		sockets = append(sockets, s)
	}
	far := time.Now().Add(time.Hour)
	buf := make([]byte, maxPacket)
	sockets[0].Interrupt()
	if _, _, _, err := sockets[0].Read(buf, far); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("a Read after Interrupt: %v", err)
	}
	ended := make(chan error)
	go func() {
		_, _, _, err := sockets[1].Read(buf, far)
		ended <- err
	}()
	sockets[1].Interrupt()
	if err := <-ended; !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("an interrupted Read: %v", err)
	}
	for _, s := range sockets {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}
}
