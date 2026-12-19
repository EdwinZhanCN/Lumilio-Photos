package hostfs

import (
	"os"
	"reflect"
	"syscall"
	"testing"
)

func TestTerminationSignalsSetAndOrder(t *testing.T) {
	want := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if got := TerminationSignals(); !reflect.DeepEqual(got, want) {
		t.Fatalf("TerminationSignals() = %v, want %v", got, want)
	}
}

func TestTerminationSignalsReturnsFreshSlice(t *testing.T) {
	first := TerminationSignals()
	first[0] = syscall.SIGHUP
	first[1] = nil
	want := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if got := TerminationSignals(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after mutation TerminationSignals() = %v, want %v", got, want)
	}
}
