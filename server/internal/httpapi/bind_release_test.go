//go:build release

package httpapi

import (
	"strings"
	"testing"
)

// With the tag release a contract operation without an operation stops
// startup.
func TestUnclaimedOperationStopsStartup(t *testing.T) {
	_, err := Bind(baseConfig(newWorld()))
	if err == nil || !strings.Contains(err.Error(), "has no operation") {
		t.Fatalf("%v", err)
	}
}
