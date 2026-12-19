package app

import (
	"sync/atomic"
	"testing"

	"lumilio.dev/server/internal/httpapi"
)

// The schema of settings is registered at its batch with its table, and the
// wiring is the unit's own (DESIGN 4.2).
func TestSettingsSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "settings", 17, "settings")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "settings" {
			found = w.Batch == 17
		}
	}
	if !found {
		t.Error("settings is not wired at batch 17")
	}
}

type fakeCert struct{ status string }

func (f *fakeCert) CertificateStatus() httpapi.CertificateStatus {
	return httpapi.CertificateStatus{Hostname: "h", Status: f.status}
}

// The certificate status comes from the transport once it has been seen ready
// and stays the transport's after shutdown clears ready (the old server never
// removed the provider once set).
func TestCertificateStatusSurvivesShutdown(t *testing.T) {
	var (
		ready atomic.Bool
		seen  atomic.Pointer[certSource]
		tr    certSource
	)
	cert := transportCertificate(&ready, func() certSource { return tr }, &seen)
	if _, ok := cert(); ok {
		t.Fatal("reported before the transport exists")
	}
	tr = &fakeCert{status: "active"}
	if _, ok := cert(); ok {
		t.Fatal("reported before ready")
	}
	ready.Store(true)
	if c, ok := cert(); !ok || c.Status != "active" || c.Hostname != "h" {
		t.Fatalf("ready: %+v %v", c, ok)
	}
	ready.Store(false) // shutdown
	tr.(*fakeCert).status = "expired"
	if c, ok := cert(); !ok || c.Status != "expired" {
		t.Errorf("after shutdown: %+v %v", c, ok)
	}
}
