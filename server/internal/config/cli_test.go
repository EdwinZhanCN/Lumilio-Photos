package config

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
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
	got := strings.Join(ProfileNames(true), ",")
	if got != "dev-vite,docker-http,docker-acme" {
		t.Fatalf("operator profiles = %s", got)
	}
	if len(ProfileNames(false)) != 6 {
		t.Fatal("profile count")
	}
}

func TestOperatorInputRules(t *testing.T) {
	cases := []struct {
		name   ProfileName
		in     ProfileInputs
		accept bool
	}{
		{ProfileDockerACME, ProfileInputs{Hostname: "photos.example.com", Email: "a@example.com"}, true},
		{ProfileDockerACME, ProfileInputs{Email: "a@example.com"}, false},
		{ProfileDockerACME, ProfileInputs{Hostname: "photos.example.com"}, false},
		{ProfileDockerACME, ProfileInputs{Hostname: "localhost", Email: "a@example.com"}, false},
		{ProfileDockerACME, ProfileInputs{Hostname: "photos.example.com", Email: "a@example.com", Listen: ":1"}, false},
		{ProfileDockerACME, ProfileInputs{Hostname: "photos.example.com", Email: "a@example.com", TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, false},
		{ProfileDockerHTTP, ProfileInputs{}, true},
		{ProfileDockerHTTP, ProfileInputs{Listen: "127.0.0.1:7000", TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, true},
		{ProfileDockerHTTP, ProfileInputs{Hostname: "photos.example.com"}, false},
		{ProfileDockerHTTP, ProfileInputs{Listen: "7000"}, false},
		{ProfileDevVite, ProfileInputs{}, true},
		{ProfileDevVite, ProfileInputs{Listen: ":1"}, false},
		{ProfileDevVite, ProfileInputs{Email: "a@example.com"}, false},
		{ProfileDesktopLocal, ProfileInputs{}, false}, // not an operator profile
		{"nope", ProfileInputs{}, false},
	}
	for _, c := range cases {
		_, err := GenerateManifest(c.name, c.in)
		if (err == nil) != c.accept {
			t.Errorf("%s %+v: err=%v accept=%v", c.name, c.in, err, c.accept)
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
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode())
	}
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

func TestUpgradeAtCurrentVersionIsANoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	run(t, initArgs(path)...)
	before, _ := os.ReadFile(path)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(path, old, old)
	out, err := run(t, "upgrade", "--config", path)
	if err != nil || !strings.Contains(out, "nothing to upgrade") {
		t.Fatalf("%q %v", out, err)
	}
	after, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if !bytes.Equal(before, after) || !st.ModTime().Equal(old) {
		t.Fatal("no-op upgrade changed the file")
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Fatal(".bak written")
	}
}

func TestUpgradeRefusesNewerAndWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	content := "schema_version = 7\n"
	os.WriteFile(path, []byte(content), 0o600)
	_, err := run(t, "upgrade", "--config", path)
	if !errors.Is(err, ErrManifestIncompatible) {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != content {
		t.Fatal("changed")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("left files: %v", entries)
	}
}

// A synthetic step proves the runner: rename a key, stamp the version, the
// result decodes strictly, and the version moves one at a time.
func TestUpgradeRunnerWithSteps(t *testing.T) {
	// Take the current manifest and pretend version 1 had `old_listen`.
	m := tree(t, validTOML)
	srv := m["server"].(map[string]any)
	srv["old_listen"] = srv["listen"]
	delete(srv, "listen")
	steps := []manifestStep{{From: 1, Apply: func(tr map[string]any) error {
		s := tr["server"].(map[string]any)
		s["listen"] = s["old_listen"]
		delete(s, "old_listen")
		return nil
	}}}
	up, err := upgradeManifest([]byte(encodeTree(t, m)), steps, 2)
	if err == nil {
		// current=2 but manifest struct has no v2 differences: decode is
		// strict on the same struct, so the upgraded tree must load.
		if up.From != 1 || up.To != 2 || up.Data == nil {
			t.Fatalf("%+v", up)
		}
		if !strings.Contains(string(up.Data), "schema_version = 2") {
			t.Fatal("version not stamped")
		}
	} else {
		t.Fatal(err)
	}
	// a missing step is an error
	if _, err := upgradeManifest([]byte(encodeTree(t, m)), nil, 2); err == nil || !strings.Contains(err.Error(), "no upgrade step") {
		t.Fatalf("err = %v", err)
	}
	// a failing step is an error and yields no data
	bad := []manifestStep{{From: 1, Apply: func(map[string]any) error { return errors.New("boom") }}}
	if up, err := upgradeManifest([]byte(encodeTree(t, m)), bad, 2); err == nil || up.Data != nil {
		t.Fatalf("err = %v", err)
	}
	// an upgraded manifest that is incomplete is refused
	hole := []manifestStep{{From: 1, Apply: func(tr map[string]any) error { delete(tr, "tools"); return nil }}}
	if _, err := upgradeManifest([]byte(encodeTree(t, tree(t, validTOML))), hole, 2); err == nil {
		t.Fatal("incomplete upgrade accepted")
	}
}

func TestEncodeUpgradedRoundTrips(t *testing.T) {
	var raw manifest
	if err := toml.Unmarshal([]byte(validTOML), &raw); err != nil {
		t.Fatal(err)
	}
	data, err := encodeUpgraded(raw, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	a := parseOK(t, validTOML)
	b := parseOK(t, string(data))
	a.ManifestSHA256, b.ManifestSHA256 = "", ""
	if a.Database != b.Database || a.Auth != b.Auth || a.Execution != b.Execution || a.Storage != b.Storage {
		t.Fatalf("round trip changed values:\n%+v\n%+v", a, b)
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

func TestListenConflictTable(t *testing.T) {
	cases := []struct {
		l, r string
		want bool
	}{
		{":443", ":80", false},
		{":80", ":80", true},
		{":80", "127.0.0.1:80", true},
		{"0.0.0.0:80", "127.0.0.1:80", true},
		{"0.0.0.0:80", "[::1]:80", false},
		{"127.0.0.1:80", "127.0.0.2:80", false},
		{"localhost:80", "LOCALHOST:80", true},
		{"garbage", ":80", false},
	}
	for _, c := range cases {
		if got := listenAddressesConflict(c.l, c.r); got != c.want {
			t.Errorf("%q %q = %v", c.l, c.r, got)
		}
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
		err := checkRuntimeHealth(ServerConfig{Listen: srv.Listener.Addr().String(), TLS: TLSConfig{Mode: TLSModeOff}})
		srv.Close()
		if (err == nil) != c.ok {
			t.Errorf("status %d: err=%v", c.status, err)
		}
	}
}

// upgradeFixture builds an env whose step renames server.old_listen to
// server.listen and whose current version is 2. The strict loader maps the v2
// stamp back to v1 because Parse only knows the package's SchemaVersion.
func upgradeFixture(t *testing.T) (upgradeEnv, string, []byte) {
	t.Helper()
	m := tree(t, validTOML)
	srv := m["server"].(map[string]any)
	srv["old_listen"] = srv["listen"]
	delete(srv, "listen")
	original := []byte(encodeTree(t, m))
	path := filepath.Join(t.TempDir(), "server.toml")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	env := upgradeEnv{
		steps: []manifestStep{{From: 1, Apply: func(tr map[string]any) error {
			s := tr["server"].(map[string]any)
			s["listen"] = s["old_listen"]
			delete(s, "old_listen")
			return nil
		}}},
		current: 2,
		load: func(p string) (Config, error) {
			b, err := os.ReadFile(p)
			if err != nil {
				return Config{}, err
			}
			return Parse(p, bytes.Replace(b, []byte("schema_version = 2"), []byte("schema_version = 1"), 1))
		},
	}
	return env, path, original
}

func runUpgradeEnv(env upgradeEnv, path string) (string, error) {
	var out, errb bytes.Buffer
	err := runUpgradeWith(env, []string{"--config", path}, &out, &errb)
	return out.String(), err
}

func noUpgradeTemp(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path + ".upgrade"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".upgrade left behind: %v", err)
	}
}

func TestUpgradeWritesBackupThenInstalls(t *testing.T) {
	env, path, original := upgradeFixture(t)
	out, err := runUpgradeEnv(env, path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "upgraded") {
		t.Fatalf("out = %q", out)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil || !bytes.Equal(bak, original) {
		t.Fatalf(".bak = %q, %v", bak, err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "schema_version = 2") || strings.Contains(string(got), "old_listen") || bytes.Equal(got, original) {
		t.Fatalf("upgraded file:\n%s", got)
	}
	noUpgradeTemp(t, path)
}

func TestUpgradeRefusesExistingBackup(t *testing.T) {
	env, path, original := upgradeFixture(t)
	if err := os.WriteFile(path+".bak", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runUpgradeEnv(env, path); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, original) {
		t.Fatal("original changed")
	}
	if b, _ := os.ReadFile(path + ".bak"); string(b) != "keep" {
		t.Fatal(".bak changed")
	}
	noUpgradeTemp(t, path)
}

func TestUpgradeFailedStrictReloadLeavesOriginal(t *testing.T) {
	env, path, original := upgradeFixture(t)
	env.load = func(string) (Config, error) { return Config{}, errors.New("rejected") }
	if _, err := runUpgradeEnv(env, path); err == nil || !strings.Contains(err.Error(), "failed strict validation") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, original) {
		t.Fatal("original changed")
	}
	if _, err := os.Stat(path + ".bak"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".bak written: %v", err)
	}
	noUpgradeTemp(t, path)
}
