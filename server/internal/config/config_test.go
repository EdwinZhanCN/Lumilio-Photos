package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const validTOML = `schema_version = 1
environment = "test"

[database]
path = "/state/library.sqlite3"
queue_path = "/state/river.sqlite3"

[server]
listen = "127.0.0.1:6680"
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
dir = "/state/logs"
console_format = "console"
file_format = "json"
repository_audit_verbose = false

[storage]
path = "/storage"
cloud_state_path = "/state/cloud"
backups_path = "/state/backups"

[repository_scan]
interval_seconds = 3600
settle_seconds = 1

[repository_trash]
retention_days = 30

[auth]
secret_key_file = "/state/secrets/key"
access_token_ttl = "15m"
refresh_token_ttl = "1h"
media_token_ttl = "10m"

[auth.passkey]
enabled = true
name = "Lumilio Judge"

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
deployment_id = "judge"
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
macro_workers = 16
max_waiting = 256
ffmpeg_threads = 3
ffmpeg_software_preset = "veryfast"
`

func parseOK(t *testing.T, src string) Config {
	t.Helper()
	cfg, err := Parse("/etc/lumilio/server.toml", []byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

func tree(t *testing.T, src string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := toml.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func encodeTree(t *testing.T, m map[string]any) string {
	t.Helper()
	b, err := toml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// at returns the table holding the last element of a dotted path.
func at(t *testing.T, m map[string]any, dotted string) (map[string]any, string) {
	t.Helper()
	parts := strings.Split(dotted, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			t.Fatalf("no table %q in %q", p, dotted)
		}
		cur = next
	}
	return cur, parts[len(parts)-1]
}

func TestValidManifestLoads(t *testing.T) {
	cfg := parseOK(t, validTOML)
	if cfg.SchemaVersion != 1 || cfg.Environment != "test" {
		t.Fatalf("header: %+v", cfg)
	}
	if cfg.Database.Path != "/state/library.sqlite3" || cfg.Storage.Path != "/storage" {
		t.Fatalf("paths: %+v %+v", cfg.Database, cfg.Storage)
	}
	if cfg.Auth.RateLimit.Window != 10*time.Second || cfg.Auth.RefreshTokenTTL != time.Hour {
		t.Fatalf("durations: %+v", cfg.Auth)
	}
	if len(cfg.Ignored) != 1 || cfg.Ignored[0] != QueuePathKey {
		t.Fatalf("Ignored = %v", cfg.Ignored)
	}
	if cfg.ManifestPath != "/etc/lumilio/server.toml" || len(cfg.ManifestSHA256) != 64 {
		t.Fatalf("identity: %q %q", cfg.ManifestPath, cfg.ManifestSHA256)
	}
}

// INV-04: one case per key, missing.
func TestEveryKeyIsRequired(t *testing.T) {
	keys := manifestKeys()
	if len(keys) != 59 {
		t.Fatalf("manifest has %d keys; the file next.sh writes has 59", len(keys))
	}
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			m := tree(t, validTOML)
			tbl, leaf := at(t, m, key)
			if _, ok := tbl[leaf]; !ok {
				t.Fatalf("valid manifest lacks %s", key)
			}
			delete(tbl, leaf)
			_, err := Parse("/etc/x.toml", []byte(encodeTree(t, m)))
			if err == nil || !strings.Contains(err.Error(), key+" is required") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestEverySectionIsRequired(t *testing.T) {
	for _, section := range []string{"database", "server", "logging", "storage", "repository_scan", "repository_trash",
		"auth", "transcode", "lumen", "tools", "execution", "server.tls", "server.proxy", "auth.passkey", "auth.rate_limit"} {
		t.Run(section, func(t *testing.T) {
			m := tree(t, validTOML)
			tbl, leaf := at(t, m, section)
			delete(tbl, leaf)
			_, err := Parse("/etc/x.toml", []byte(encodeTree(t, m)))
			if err == nil || !strings.Contains(err.Error(), "["+section+"] is required") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestUnknownKeyIsRefusedAtEveryTable(t *testing.T) {
	for _, section := range []string{"", "database", "server", "server.tls", "server.proxy", "logging", "storage",
		"repository_scan", "repository_trash", "auth", "auth.passkey", "auth.rate_limit", "transcode", "lumen", "tools", "execution"} {
		t.Run("["+section+"]", func(t *testing.T) {
			m := tree(t, validTOML)
			target := m
			if section != "" {
				tbl, leaf := at(t, m, section)
				target = tbl[leaf].(map[string]any)
			}
			target["surprise"] = "x"
			if _, err := Parse("/etc/x.toml", []byte(encodeTree(t, m))); err == nil {
				t.Fatal("unknown key accepted")
			}
		})
	}
}

func TestNoEnvironmentOverride(t *testing.T) {
	t.Setenv("LUMILIO_SERVER_LISTEN", "0.0.0.0:1")
	t.Setenv("LISTEN", "0.0.0.0:1")
	if cfg := parseOK(t, validTOML); cfg.Server.Listen != "127.0.0.1:6680" {
		t.Fatalf("Listen = %q", cfg.Server.Listen)
	}
}

func TestSchemaVersionTable(t *testing.T) {
	cases := []struct {
		version string
		want    error // nil: loads
		text    string
	}{
		{"1", nil, ""},
		{"2", ErrManifestIncompatible, "newer"},
		{"6", ErrManifestIncompatible, "newer"},
		{"0", nil, "invalid"},
		{"-3", nil, "invalid"},
	}
	for _, c := range cases {
		t.Run(c.version, func(t *testing.T) {
			src := strings.Replace(validTOML, "schema_version = 1", "schema_version = "+c.version, 1)
			_, err := Parse("/etc/x.toml", []byte(src))
			if c.version == "1" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.text) {
				t.Fatalf("err = %v", err)
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	// An older supported version asks for the upgrade (none is older than 1
	// today, so the runner is exercised with a larger current).
	if err := checkManifestVersion([]byte("schema_version = 1\n"), 2); !errors.Is(err, ErrManifestUpgradeRequired) {
		t.Fatalf("older: %v", err)
	}
}

func replaceOnce(t *testing.T, src, old, repl string) string {
	t.Helper()
	if !strings.Contains(src, old) {
		t.Fatalf("fixture lacks %q", old)
	}
	return strings.Replace(src, old, repl, 1)
}

// INV-05: one function over every path key; each pair of cells.
func TestContainmentTable(t *testing.T) {
	cases := []struct {
		name, old, new string
		refused        bool
	}{
		{"cloud state inside storage", `cloud_state_path = "/state/cloud"`, `cloud_state_path = "/storage/cloud"`, true},
		{"cloud state is storage", `cloud_state_path = "/state/cloud"`, `cloud_state_path = "/storage"`, true},
		{"backups inside storage", `backups_path = "/state/backups"`, `backups_path = "/storage/b"`, true},
		{"logs inside storage", `dir = "/state/logs"`, `dir = "/storage/logs"`, true},
		{"catalog inside storage", `path = "/state/library.sqlite3"`, `path = "/storage/library.sqlite3"`, true},
		{"queue inside storage", `queue_path = "/state/river.sqlite3"`, `queue_path = "/storage/.river"`, true},
		{"secret inside storage", `secret_key_file = "/state/secrets/key"`, `secret_key_file = "/storage/key"`, true},
		{"catalog inside backups", `path = "/state/library.sqlite3"`, `path = "/state/backups/library.sqlite3"`, true},
		{"queue inside backups", `queue_path = "/state/river.sqlite3"`, `queue_path = "/state/backups/q"`, true},
		{"dotdot walks into storage", `dir = "/state/logs"`, `dir = "/state/../storage/logs"`, true},
		{"sibling with shared prefix is outside", `dir = "/state/logs"`, `dir = "/storage-logs"`, false},
		{"storage inside state is fine", `path = "/storage"`, `path = "/state/media"`, false},
		{"queue equals catalog", `queue_path = "/state/river.sqlite3"`, `queue_path = "/state/library.sqlite3"`, true},
		{"memory catalog", `path = "/state/library.sqlite3"`, `path = ":memory:"`, true},
		{"memory queue", `queue_path = "/state/river.sqlite3"`, `queue_path = ":memory:"`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := replaceOnce(t, validTOML, c.old, c.new)
			_, err := Parse("/etc/x.toml", []byte(src))
			if (err != nil) != c.refused {
				t.Fatalf("refused=%v err=%v", c.refused, err)
			}
		})
	}
}

func TestTLSStorageOutsideStorage(t *testing.T) {
	src := acmeTOML("/storage/tls")
	if _, err := Parse("/etc/x.toml", []byte(src)); err == nil || !strings.Contains(err.Error(), "server.tls.storage_path") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Parse("/etc/x.toml", []byte(acmeTOML("/state/tls"))); err != nil {
		t.Fatal(err)
	}
}

func acmeTOML(tlsStorage string) string {
	s := validTOML
	s = strings.Replace(s, `mode = "off"`, `mode = "acme"`, 1)
	s = strings.Replace(s, `hostname = ""`, `hostname = "photos.example.com"`, 1)
	s = strings.Replace(s, `http_listen = ""`, `http_listen = ":80"`, 1)
	s = strings.Replace(s, `email = ""`, `email = "admin@example.com"`, 1)
	s = strings.Replace(s, `storage_path = ""`, `storage_path = "`+tlsStorage+`"`, 1)
	s = strings.Replace(s, `listen = "127.0.0.1:6680"`, `listen = ":443"`, 1)
	return s
}

func TestRelativePathsResolveFromManifestDirectory(t *testing.T) {
	src := replaceOnce(t, validTOML, `dir = "/state/logs"`, `dir = "logs"`)
	src = replaceOnce(t, src, `exiftool_path = "exiftool"`, `exiftool_path = "bin/exiftool"`)
	cfg := parseOK(t, src)
	if cfg.Logging.LogDir != "/etc/lumilio/logs" {
		t.Fatalf("LogDir = %q", cfg.Logging.LogDir)
	}
	if cfg.Tools.ExifToolPath != "/etc/lumilio/bin/exiftool" || cfg.Tools.FFmpegPath != "ffmpeg" {
		t.Fatalf("tools = %+v", cfg.Tools)
	}
}

func TestValueRules(t *testing.T) {
	cases := []struct{ name, old, new string }{
		{"environment", `environment = "test"`, `environment = "staging"`},
		{"listen url", `listen = "127.0.0.1:6680"`, `listen = "http://127.0.0.1:6680"`},
		{"listen no port", `listen = "127.0.0.1:6680"`, `listen = "127.0.0.1"`},
		{"listen port 0", `listen = "127.0.0.1:6680"`, `listen = "127.0.0.1:0"`},
		{"listen zone", `listen = "127.0.0.1:6680"`, `listen = "[fe80::1%eth0]:80"`},
		{"log level", `level = "info"`, `level = "trace"`},
		{"console format", `console_format = "console"`, `console_format = "yaml"`},
		{"hardware accel", `hardware_accel = "none"`, `hardware_accel = "cuda"`},
		{"ttl zero", `access_token_ttl = "15m"`, `access_token_ttl = "0s"`},
		{"ttl junk", `access_token_ttl = "15m"`, `access_token_ttl = "soon"`},
		{"scan interval", `interval_seconds = 3600`, `interval_seconds = 0`},
		{"retention", `retention_days = 30`, `retention_days = 0`},
		{"ip attempts", `ip_attempts = 1000`, `ip_attempts = 0`},
		{"passkey name", `name = "Lumilio Judge"`, `name = "  "`},
		{"service type", `discovery_service_type = "_homenative._tcp"`, `discovery_service_type = "homenative"`},
		{"discovery domain", `discovery_domain = "local"`, `discovery_domain = "-bad-"`},
		{"hub url", `discovery_hub_url = ""`, `discovery_hub_url = "ftp://hub"`},
		{"static node", `discovery_static_nodes = []`, `discovery_static_nodes = ["nohost"]`},
		{"discovery without backend", `discovery_enabled = false`, `discovery_enabled = true`},
		{"cpu negative", `cpu = 4`, `cpu = -1`},
		{"memory", `memory_mib = 768`, `memory_mib = 63`},
		{"macro workers", `macro_workers = 16`, `macro_workers = 1`},
		{"max waiting", `max_waiting = 256`, `max_waiting = 0`},
		{"ffmpeg threads over cpu", `ffmpeg_threads = 3`, `ffmpeg_threads = 5`},
		{"preset", `ffmpeg_software_preset = "veryfast"`, `ffmpeg_software_preset = "placebo"`},
		{"no execution budget", `cpu = 4`, `cpu = 0`},
		{"empty tool", `ffprobe_path = "ffprobe"`, `ffprobe_path = ""`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := replaceOnce(t, validTOML, c.old, c.new)
			if c.name == "no execution budget" {
				for _, k := range []string{"image_codec = 2", "video_codec = 1", "inference = 1"} {
					src = replaceOnce(t, src, k, strings.Split(k, " ")[0]+" = 0")
				}
				src = replaceOnce(t, src, "ffmpeg_threads = 3", "ffmpeg_threads = 1")
			}
			if _, err := Parse("/etc/x.toml", []byte(src)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestNormalizeOrigin(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"http://localhost:5173", "http://localhost:5173", true},
		{"HTTPS://Photos.Example.COM:443", "https://photos.example.com", true},
		{"http://photos.example.com:80", "http://photos.example.com", true},
		{"http://[::1]:8080", "http://[::1]:8080", true},
		{"https://bücher.example", "https://xn--bcher-kva.example", true},
		{"http://192.168.1.2:3000", "http://192.168.1.2:3000", true},
		{"https://photos.example.com/", "", false},
		{"https://photos.example.com/x", "", false},
		{"https://u:p@photos.example.com", "", false},
		{"https://photos.example.com?x=1", "", false},
		{"https://photos.example.com#f", "", false},
		{"ftp://photos.example.com", "", false},
		{"https://", "", false},
		{"https://host:0", "", false},
		{"http://[fe80::1%25eth0]", "", false},
		{"not a url", "", false},
	}
	for _, c := range cases {
		got, _, err := NormalizeOrigin(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("NormalizeOrigin(%q) = %q, %v; want %q ok=%v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestOriginListIsDeduplicatedInOrder(t *testing.T) {
	src := replaceOnce(t, validTOML, `cors_allowed_origins = []`,
		`cors_allowed_origins = ["http://localhost:5173", "HTTP://LOCALHOST:5173", "https://a.example"]`)
	got := parseOK(t, src).Server.CORSAllowedOrigins
	if strings.Join(got, ",") != "http://localhost:5173,https://a.example" {
		t.Fatalf("origins = %v", got)
	}
}

func TestACMEHostnameTable(t *testing.T) {
	cases := []struct {
		host string
		ok   bool
	}{
		{"photos.example.com", true},
		{"example.com", true},
		{"Photos.Example.COM.", true}, // normalised: case and trailing dot
		{"bücher.example", true},
		{"localhost", false},
		{"com", false},
		{"co.uk", false},
		{"192.168.1.1", false},
		{"*.example.com", false},
		{"photos.example.com:443", false},
		{"-bad.example.com", false},
		{"a..example.com", false},
	}
	for _, c := range cases {
		src := strings.Replace(acmeTOML("/state/tls"), "photos.example.com", c.host, 1)
		_, err := Parse("/etc/x.toml", []byte(src))
		if (err == nil) != c.ok {
			t.Errorf("hostname %q: err=%v want ok=%v", c.host, err, c.ok)
		}
	}
	cfg := parseOK(t, strings.Replace(acmeTOML("/state/tls"), "photos.example.com", "Photos.Example.COM.", 1))
	if cfg.Server.TLS.Hostname != "photos.example.com" {
		t.Fatalf("hostname = %q", cfg.Server.TLS.Hostname)
	}
}

func TestTLSFieldsIffACME(t *testing.T) {
	for _, field := range []struct{ old, new string }{
		{`hostname = ""`, `hostname = "photos.example.com"`},
		{`http_listen = ""`, `http_listen = ":80"`},
		{`email = ""`, `email = "a@example.com"`},
		{`storage_path = ""`, `storage_path = "/state/tls"`},
	} {
		if _, err := Parse("/etc/x.toml", []byte(replaceOnce(t, validTOML, field.old, field.new))); err == nil {
			t.Errorf("mode off accepted %s", field.new)
		}
	}
	for _, field := range []string{`email = "admin@example.com"`, `http_listen = ":80"`, `storage_path = "/state/tls"`} {
		key := strings.Split(field, " ")[0]
		src := strings.Replace(acmeTOML("/state/tls"), field, key+` = ""`, 1)
		if _, err := Parse("/etc/x.toml", []byte(src)); err == nil {
			t.Errorf("acme accepted empty %s", key)
		}
	}
	// the two listeners must not collide
	src := strings.Replace(acmeTOML("/state/tls"), `http_listen = ":80"`, `http_listen = "0.0.0.0:443"`, 1)
	if _, err := Parse("/etc/x.toml", []byte(src)); err == nil {
		t.Error("conflicting listeners accepted")
	}
	// email must be a bare address
	src = strings.Replace(acmeTOML("/state/tls"), "admin@example.com", "Admin <admin@example.com>", 1)
	if _, err := Parse("/etc/x.toml", []byte(src)); err == nil {
		t.Error("display-name email accepted")
	}
}

func TestTrustedCIDRs(t *testing.T) {
	src := replaceOnce(t, validTOML, `trusted_cidrs = []`, `trusted_cidrs = ["10.1.2.3/8", "10.0.0.0/8", "::1/128"]`)
	got := parseOK(t, src).Server.Proxy.TrustedCIDRs
	if len(got) != 2 || got[0].String() != "10.0.0.0/8" || got[1].String() != "::1/128" {
		t.Fatalf("cidrs = %v", got)
	}
	for _, bad := range []string{`"0.0.0.0/0"`, `"::/0"`, `"10.0.0.1"`, `"nope"`} {
		if _, err := Parse("/etc/x.toml", []byte(replaceOnce(t, validTOML, `trusted_cidrs = []`, `trusted_cidrs = [`+bad+`]`))); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// INV-06: Load leaves the file as it was.
func TestLoadDoesNotTouchTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.toml")
	if err := os.WriteFile(path, []byte(validTOML), 0o640); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	got, _ := os.ReadFile(path)
	if !st.ModTime().Equal(old) || string(got) != validTOML {
		t.Fatal("Load changed the manifest")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("Load left files behind: %v", entries)
	}
	// a newer manifest is refused and left alone
	newer := strings.Replace(validTOML, "schema_version = 1", "schema_version = 9", 1)
	os.WriteFile(path, []byte(newer), 0o640)
	os.Chtimes(path, old, old)
	if _, err := Load(path); !errors.Is(err, ErrManifestIncompatible) {
		t.Fatalf("err = %v", err)
	}
	st, _ = os.Stat(path)
	got, _ = os.ReadFile(path)
	if !st.ModTime().Equal(old) || string(got) != newer {
		t.Fatal("Load rewrote a newer manifest")
	}
}

func TestLoadRequiresPath(t *testing.T) {
	if _, err := Load("  "); err == nil {
		t.Fatal("empty path accepted")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.toml")); err == nil {
		t.Fatal("missing file accepted")
	}
}

// Property: the closed value sets hold whatever the case of the input.
func TestEnumsAreCaseInsensitiveAndTrimmed(t *testing.T) {
	src := replaceOnce(t, validTOML, `level = "info"`, `level = "  INFO "`)
	src = replaceOnce(t, src, `environment = "test"`, `environment = "Test"`)
	cfg := parseOK(t, src)
	if cfg.Logging.Level != "info" || cfg.Environment != "test" {
		t.Fatalf("%+v %q", cfg.Logging, cfg.Environment)
	}
}

func TestProxyIsTrusted(t *testing.T) {
	cfg := parseOK(t, replaceOnce(t, validTOML, `trusted_cidrs = []`, `trusted_cidrs = ["10.0.0.0/8"]`))
	if !cfg.Server.Proxy.IsTrusted(mustAddr(t, "10.9.9.9")) || cfg.Server.Proxy.IsTrusted(mustAddr(t, "11.0.0.1")) {
		t.Fatal("IsTrusted")
	}
}

func TestEncodedLiteralsRoundTrip(t *testing.T) {
	for _, s := range []string{"plain", `quo"te`, `back\slash`, "tab\tnl\nbell\a", "ünï", ""} {
		var m map[string]string
		if err := toml.Unmarshal([]byte("k = "+tomlString(s)+"\n"), &m); err != nil || m["k"] != s {
			t.Errorf("%q -> %v %q", s, err, m["k"])
		}
	}
}

func TestSecretsNeverEchoed(t *testing.T) {
	// A refusal names keys, never values: a bad value must not reach the error.
	src := replaceOnce(t, validTOML, `name = "Lumilio Judge"`, `name = ""`)
	src = replaceOnce(t, src, `secret_key_file = "/state/secrets/key"`, `secret_key_file = "/storage/hunter2"`)
	_, err := Parse("/etc/x.toml", []byte(src))
	if err == nil || bytes.Contains([]byte(err.Error()), []byte("hunter2")) {
		t.Fatalf("err = %v", err)
	}
}
