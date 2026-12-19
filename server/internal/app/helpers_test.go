package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

const manifestTemplate = `schema_version = 1
environment = "test"

[database]
path = "%[1]s/state/library.sqlite3"
queue_path = "%[1]s/state/river.sqlite3"

[server]
listen = "127.0.0.1:%[2]d"
cors_allowed_origins = []
web_root = ""

[server.tls]
mode = "off"
hostname = ""
http_listen = ""
email = ""
storage_path = ""

[server.proxy]
trusted_cidrs = []

[logging]
level = "info"
dir = "%[1]s/state/logs"
console_format = "console"
file_format = "json"
repository_audit_verbose = false

[storage]
path = "%[1]s/media"
cloud_state_path = "%[1]s/state/cloud"
backups_path = "%[1]s/state/backups"

[repository_scan]
interval_seconds = 3600
settle_seconds = 1

[repository_trash]
retention_days = 30

[auth]
secret_key_file = "%[1]s/state/secrets/lumilio_secret_key"
access_token_ttl = "15m"
refresh_token_ttl = "1h"
media_token_ttl = "10m"

[auth.passkey]
enabled = true
name = "Test"

[auth.rate_limit]
ip_attempts = 1000
subject_attempts = 3
window = "10s"
lockout = "2s"
max_entries = 10000

[transcode]
hardware_accel = "none"

[lumen]
discovery_enabled = false
discovery_mdns_enabled = false
discovery_hub_url = ""
discovery_static_nodes = []
discovery_service_type = "_homenative._tcp"
discovery_domain = "local"
deployment_id = "test"
resolve_timeout = "1s"
connect_timeout = "5s"
scan_interval = "30s"

[tools]
exiftool_path = "exiftool"
ffmpeg_path = "ffmpeg"
ffprobe_path = "ffprobe"

[execution]
cpu = 4
disk_io = 4
image_codec = 2
video_codec = 1
inference = 1
memory_mib = 768
macro_workers = 4
max_waiting = 256
ffmpeg_threads = 3
ffmpeg_software_preset = "veryfast"
`

func testConfig(t *testing.T, dir string) config.Config {
	t.Helper()
	cfg, err := config.Parse(filepath.Join(dir, "server.toml"), []byte(fmt.Sprintf(manifestTemplate, dir, freePort(t))))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// isolate gives a test an empty registry and restores the real one after it.
func isolate(t *testing.T) {
	t.Helper()
	savedW, savedS, savedR, savedE := registered, schemaTable, restorer, registerError
	registered, restorer, registerError = nil, nil, nil
	schemaTable = append([]schemaEntry(nil), savedS...)
	t.Cleanup(func() { registered, schemaTable, restorer, registerError = savedW, savedS, savedR, savedE })
}

// server is one Run on a goroutine of a test group.
type server struct {
	t      *testing.T
	clk    clock.Clock
	grp    *run.Group
	cancel context.CancelFunc
	ready  *wait.Gate
	done   *wait.Gate
	addrs  []string
	runErr error
	starts atomic.Int32
	sig    wait.Signal
}

func startServer(t *testing.T, dir string) *server {
	t.Helper()
	return startServerWith(t, dir, Options{})
}

// startServerWith is startServer with opts; its Clock and Ready are the
// server's own.
func startServerWith(t *testing.T, dir string, opts Options) *server {
	t.Helper()
	s := &server{t: t, clk: clock.System(), ready: wait.NewGate(), done: wait.NewGate()}
	s.grp = run.NewGroup(s.clk)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	cfg := testConfig(t, dir)
	s.grp.Go("run", func(wait.Deadline) {
		defer s.ready.Open() // a failed Run must not leave the test waiting
		defer s.done.Open()
		opts.Clock = s.clk
		opts.Ready = func(i Info) {
			s.addrs = i.Addrs
			s.starts.Add(1)
			s.sig.Notify()
			s.ready.Open()
		}
		s.runErr = Run(ctx, cfg, opts)
	})
	return s
}

func (s *server) awaitReady() {
	s.t.Helper()
	if err := s.ready.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		s.t.Fatalf("server did not become ready: %v", err)
	}
	if s.done.IsOpen() {
		s.t.Fatalf("Run ended before it served: %v", s.runErr)
	}
}

// stop cancels the process and waits for Run to return.
func (s *server) stop() error {
	s.t.Helper()
	s.cancel()
	if err := s.done.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		s.t.Fatalf("Run did not return after cancel: %v", err)
	}
	return s.runErr
}

func (s *server) get(path string) (int, string) {
	s.t.Helper()
	c := &http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get("http://" + s.addrs[0] + path)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf)
	return resp.StatusCode, string(buf[:n])
}

// awaitStarts waits until n generations have served.
func (s *server) awaitStarts(n int32) {
	s.t.Helper()
	w := s.sig.Waiter()
	dl := wait.Quiesce.Start(s.clk)
	for s.starts.Load() < n {
		if err := w.Wait(dl); err != nil {
			s.t.Fatalf("%d generations served, want %d: %v (run: %v)", s.starts.Load(), n, err, s.runErr)
		}
	}
}

// freePort is a loopback port nothing listens on now: the manifest refuses 0.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
