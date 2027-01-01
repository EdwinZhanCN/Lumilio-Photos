package config

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/native/hostfs/hostfstest"
)

func TestEveryProfileBuildsAndLoads(t *testing.T) {
	for _, p := range Profiles() {
		t.Run(string(p.Name), func(t *testing.T) {
			raw, err := p.Build(ProfileInputs{})
			if err != nil {
				t.Fatal(err)
			}
			data, err := encodeProfile(p, raw, SchemaID)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(data), "#:schema "+SchemaID+"\n") {
				t.Fatal("no schema directive")
			}
			cfg, err := Parse("/", data)
			if err != nil {
				t.Fatalf("profile manifest refused: %v\n%s", err, data)
			}
			if cfg.SchemaVersion != 1 {
				t.Fatal("version")
			}
		})
	}
}

func TestProfileNames(t *testing.T) {
	got := strings.Join(ProfileNames(), ",")
	if got != "dev,desktop-local,desktop-lan-http,docker-http,docker-caddy" {
		t.Fatalf("profiles = %s", got)
	}
}

func TestOperatorInputRules(t *testing.T) {
	cases := []struct {
		name   ProfileName
		in     ProfileInputs
		accept bool
	}{
		{ProfileDockerHTTP, ProfileInputs{}, true},
		{ProfileDockerHTTP, ProfileInputs{Listen: "127.0.0.1:7000", TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, true},
		{ProfileDockerHTTP, ProfileInputs{Listen: "7000"}, false},
		{ProfileDev, ProfileInputs{}, true},
		{ProfileDev, ProfileInputs{Listen: ":1"}, false},
		{ProfileDockerCaddy, ProfileInputs{}, true},
		{ProfileDockerCaddy, ProfileInputs{Listen: ":6680"}, false},
		{ProfileDockerCaddy, ProfileInputs{TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, false},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m"}, true},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", Listen: "127.0.0.1:7000"}, true},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", Listen: "0.0.0.0:6680"}, false},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", Listen: ":6680"}, false},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, false},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", HardwareAccel: "none"}, true},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s", StorageDir: "/m", HardwareAccel: "metal"}, false},
		{ProfileDesktopLocal, ProfileInputs{StorageDir: "/m"}, false},
		{ProfileDesktopLocal, ProfileInputs{StateDir: "/s"}, false},
		{ProfileDesktopLANHTTP, ProfileInputs{StateDir: "/s", StorageDir: "/m"}, true},
		{ProfileDesktopLANHTTP, ProfileInputs{StateDir: "/s", StorageDir: "/m", Listen: "0.0.0.0:7000"}, true},
		{ProfileDesktopLANHTTP, ProfileInputs{StateDir: "/s", StorageDir: "/m", Listen: "127.0.0.1:7000"}, false},
		{ProfileDesktopLANHTTP, ProfileInputs{StateDir: "/s", StorageDir: "/m", TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, false},
		{ProfileDesktopLANHTTP, ProfileInputs{StorageDir: "/m"}, false},
		{"nope", ProfileInputs{}, false},
	}
	for _, c := range cases {
		_, err := GenerateManifest(c.name, c.in)
		if (err == nil) != c.accept {
			t.Errorf("%s %+v: err=%v accept=%v", c.name, c.in, err, c.accept)
		}
	}
}

// A desktop manifest keeps everything in the directories it is given, on the
// port it is given, and finds Lumi nodes on this machine, with mDNS and at the
// addresses it is given.
func TestDesktopManifests(t *testing.T) {
	for name, listen := range map[ProfileName]string{ProfileDesktopLocal: "127.0.0.1:7000", ProfileDesktopLANHTTP: "0.0.0.0:7000"} {
		data, err := GenerateManifest(name, ProfileInputs{StateDir: "/app data/server", StorageDir: "/pictures", Listen: listen, LumenNodes: []string{"lumi.local:50051"}})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := Parse("/", data)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Server.Listen != listen || cfg.Database.Path != filepath.FromSlash("/app data/server/library.sqlite3") || cfg.Storage.Path != filepath.FromSlash("/pictures") {
			t.Errorf("%s: listen %q, database %q, storage %q", name, cfg.Server.Listen, cfg.Database.Path, cfg.Storage.Path)
		}
		if !cfg.Lumen.DiscoveryMDNSEnabled {
			t.Errorf("%s: mDNS is off", name)
		}
		if !slices.Equal(cfg.Lumen.DiscoveryStaticNodes, []string{"127.0.0.1:50051", "lumi.local:50051"}) {
			t.Errorf("%s: static nodes %q", name, cfg.Lumen.DiscoveryStaticNodes)
		}
	}
}

// --lumen-node adds to the profile's nodes, and only a host:port.
func TestInitLumenNode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	if _, err := run(t, initArgs(path, "--lumen-node", "10.0.0.9")...); err == nil || !strings.Contains(err.Error(), "host:port") {
		t.Errorf("a node without a port: %v", err)
	}
	if _, err := run(t, initArgs(path, "--lumen-node", "10.0.0.9:50051", "--lumen-node", "lumi:50051")...); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || !slices.Equal(cfg.Lumen.DiscoveryStaticNodes, []string{"10.0.0.9:50051", "lumi:50051"}) {
		t.Errorf("static nodes %q, %v", cfg.Lumen.DiscoveryStaticNodes, err)
	}
}

// --hardware-accel replaces the profile's "auto" and leaves it otherwise.
func TestInitHardwareAccel(t *testing.T) {
	for want, extra := range map[string][]string{"auto": nil, "none": {"--hardware-accel", "none"}} {
		path := filepath.Join(t.TempDir(), "server.toml")
		if _, err := run(t, initArgs(path, extra...)...); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Transcode.HardwareAccel != want {
			t.Errorf("%q: hardware_accel %q, want %q", extra, cfg.Transcode.HardwareAccel, want)
		}
	}
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	err := RunCLI(args, &out, &errb)
	return out.String(), err
}

func initArgs(path string, extra ...string) []string {
	return append([]string{"init", "--profile", "docker-http", "--state-dir", filepath.Dir(path) + "/state",
		"--storage-dir", filepath.Dir(path) + "/storage", "--output", path}, extra...)
}

func TestInitCreatesLoadableManifest0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "etc", "server.toml")
	out, err := run(t, initArgs(path)...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "wrote "+path) || !strings.Contains(out, "security warning") {
		t.Fatalf("out = %q", out)
	}
	hostfstest.CheckMode(t, path, 0o600)
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Fatal("init wrote a .bak")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary file left: %v", entries)
	}
}

func TestInitRefusesExistingUnlessForce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	os.WriteFile(path, []byte("keep me\n"), 0o600)
	if _, err := run(t, initArgs(path)...); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "keep me\n" {
		t.Fatal("existing file changed")
	}
	if _, err := run(t, initArgs(path, "--force")...); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
}

// INV-06: --force never replaces a newer manifest; an unreadable version is replaced.
func TestInitForceVersionTable(t *testing.T) {
	cases := []struct {
		name, content string
		replaced      bool
	}{
		{"newer", "schema_version = 2\nfoo = 1\n", false},
		{"much newer", "schema_version = 99\n", false},
		{"same", "schema_version = 1\n", true},
		{"older", "schema_version = 0\n", true},
		{"no version", "foo = 1\n", true},
		{"string version", "schema_version = \"9\"\n", true},
		{"not toml", "\x00 not = = toml", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "server.toml")
			os.WriteFile(path, []byte(c.content), 0o600)
			_, err := run(t, initArgs(path, "--force")...)
			b, _ := os.ReadFile(path)
			if c.replaced {
				if err != nil || string(b) == c.content {
					t.Fatalf("err=%v replaced=%v", err, string(b) != c.content)
				}
				if _, err := os.Stat(path + ".bak"); err == nil {
					t.Fatal("init wrote a .bak")
				}
				return
			}
			if err == nil || string(b) != c.content {
				t.Fatalf("err=%v content=%q", err, b)
			}
		})
	}
}

func TestInitUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"init"},
		{"init", "--profile", "docker-http"},
		{"init", "--output", "x.toml"},
		{"init", "--profile", "desktop-local", "--output", filepath.Join(t.TempDir(), "x.toml")},
		{"init", "--profile", "docker-http", "--output", filepath.Join(t.TempDir(), "x.toml"), "extra"},
		{},
		{"bogus"},
	} {
		if _, err := run(t, args...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
}

func TestValidateReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	if _, err := run(t, initArgs(path)...); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "validate", "--config", path)
	if err != nil || !strings.HasPrefix(out, "configuration valid\n") {
		t.Fatalf("%q %v", out, err)
	}
	os.WriteFile(path, []byte("schema_version = 1\n"), 0o600)
	if _, err := run(t, "validate", "--config", path); err == nil {
		t.Fatal("incomplete manifest validated")
	}
	if _, err := run(t, "validate"); err == nil {
		t.Fatal("no --config accepted")
	}
}

func TestLocalDialAddress(t *testing.T) {
	cases := map[string]string{
		":6680": "127.0.0.1:6680", "0.0.0.0:80": "127.0.0.1:80", "[::]:80": "127.0.0.1:80",
		"10.0.0.5:80": "10.0.0.5:80", "localhost:80": "localhost:80",
	}
	for in, want := range cases {
		got, err := localDialAddress(in)
		if err != nil || got != want {
			t.Errorf("%q -> %q %v", in, got, err)
		}
	}
	if _, err := localDialAddress("nope"); err == nil {
		t.Fatal("accepted")
	}
}

func TestHealthcheck(t *testing.T) {
	for _, c := range []struct {
		status int
		ok     bool
	}{{200, true}, {503, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/health/ready" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(c.status)
		}))
		err := checkRuntimeHealth(ServerConfig{Listen: srv.Listener.Addr().String()})
		srv.Close()
		if (err == nil) != c.ok {
			t.Errorf("status %d: err=%v", c.status, err)
		}
	}
}
