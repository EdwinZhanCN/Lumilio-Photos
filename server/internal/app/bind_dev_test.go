//go:build !release

package app

import (
	"testing"
)

// Until every unit is wired a contract operation without a route answers 501
// bootstrap/not-implemented (DESIGN 9.1, amendment 148).
func TestAnUnwiredOperationAnswers501(t *testing.T) {
	isolate(t)
	s := startServer(t, t.TempDir())
	s.awaitReady()
	code, body := s.get("/api/v1/auth/csrf")
	if code != 501 {
		t.Errorf("GET /api/v1/auth/csrf = %d %s", code, body)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
}
