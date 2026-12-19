package config

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RunCLI runs one `config` subcommand: init, validate, upgrade or
// healthcheck. args are those after the word `config`. These are the only
// writers of a manifest (INV-06); Load and the server reach none of them.
func RunCLI(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: lumilio-server config <init|validate|upgrade|healthcheck> [options]")
	}
	switch args[0] {
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "upgrade":
		return runUpgrade(args[1:], stdout, stderr)
	case "healthcheck":
		return runHealthcheck(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown config command %q (want init, validate, upgrade, or healthcheck)", args[0])
	}
}

type repeatedStrings []string

func (v *repeatedStrings) String() string { return strings.Join(*v, ",") }
func (v *repeatedStrings) Set(s string) error {
	*v = append(*v, s)
	return nil
}

func runInit(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("lumilio-server config init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profile := flags.String("profile", "", strings.Join(ProfileNames(true), " or "))
	hostname := flags.String("hostname", "", "ACME certificate hostname (docker-acme)")
	email := flags.String("email", "", "ACME account email (docker-acme)")
	listen := flags.String("listen", "", "application listener (docker-http; defaults to :6680)")
	output := flags.String("output", "", "destination server.toml")
	force := flags.Bool("force", false, "replace an existing output file")
	stateDir := flags.String("state-dir", "", "application state path (uses the profile default when empty)")
	storageDir := flags.String("storage-dir", "", "media storage path (uses the profile default when empty)")
	var trusted repeatedStrings
	flags.Var(&trusted, "trusted-proxy", "proxy CIDR trusted for client-IP recovery (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("config init does not accept positional arguments")
	}
	if strings.TrimSpace(*profile) == "" || strings.TrimSpace(*output) == "" {
		return errors.New("config init requires --profile and --output")
	}
	data, err := GenerateManifest(ProfileName(strings.TrimSpace(*profile)), ProfileInputs{
		Hostname:          strings.TrimSpace(*hostname),
		Email:             strings.TrimSpace(*email),
		Listen:            strings.TrimSpace(*listen),
		TrustedProxyCIDRs: trusted,
		StateDir:          strings.TrimSpace(*stateDir),
		StorageDir:        strings.TrimSpace(*storageDir),
	})
	if err != nil {
		return err
	}
	path, err := filepath.Abs(strings.TrimSpace(*output))
	if err != nil {
		return err
	}
	existing, err := os.ReadFile(path)
	switch {
	case err == nil:
		if !*force {
			return fmt.Errorf("refusing to overwrite existing config %s (use --force)", path)
		}
		// INV-06: --force replaces a manifest, never one newer than this
		// build. A version that cannot be read is replaced, as before.
		if v, ok := readSchemaVersion(existing); ok && v > SchemaVersion {
			return fmt.Errorf("refusing to replace %s: schema_version = %d is newer than this build supports (%d)", path, v, SchemaVersion)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		if !*force {
			return fmt.Errorf("inspect output %s: %w", path, err)
		}
		// TODO(port): the old init --force replaced a file it could not read;
		// kept, since an unreadable file has no readable version to protect.
	}
	if err := writeAtomic(path, data); err != nil {
		return err
	}
	cfg, err := Load(path)
	if err != nil {
		return errors.Join(fmt.Errorf("generated config failed strict reload: %w", err), os.Remove(path))
	}
	outf(stdout, "wrote %s\n", path)
	writeReport(stdout, cfg)
	return nil
}

// writeAtomic installs data at path through a temporary file and a rename,
// mode 0600.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".server.toml-*")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("install config %s: %w", path, err)
	}
	return nil
}

func runValidate(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("lumilio-server config validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", "", "complete runtime TOML manifest")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*path) == "" {
		return errors.New("config validate requires --config <path>")
	}
	cfg, err := Load(strings.TrimSpace(*path))
	if err != nil {
		return err
	}
	outln(stdout, "configuration valid")
	writeReport(stdout, cfg)
	return nil
}

// runUpgrade rewrites an older supported manifest. The previous file is kept
// as <file>.bak, and the result must pass the strict load before it replaces
// the original.
func runUpgrade(args []string, stdout, stderr io.Writer) error {
	return runUpgradeWith(upgradeEnv{steps: manifestSteps, current: SchemaVersion, load: Load}, args, stdout, stderr)
}

// upgradeEnv is the step table, current version and strict loader the upgrade
// write path runs against. Production passes the package's own; tests pass a
// synthetic table so the write path is reachable before a second version exists.
type upgradeEnv struct {
	steps   []manifestStep
	current int
	load    func(path string) (Config, error)
}

func runUpgradeWith(env upgradeEnv, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("lumilio-server config upgrade", flag.ContinueOnError)
	flags.SetOutput(stderr)
	pathFlag := flags.String("config", "", "runtime TOML manifest to upgrade in place")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*pathFlag) == "" {
		return errors.New("config upgrade requires --config <path>")
	}
	path, err := filepath.Abs(strings.TrimSpace(*pathFlag))
	if err != nil {
		return err
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	up, err := upgradeManifest(original, env.steps, env.current)
	if err != nil {
		return fmt.Errorf("upgrade %s: %w", path, err)
	}
	if up.Data == nil {
		outf(stdout, "%s is already at schema_version %d; nothing to upgrade\n", path, up.To)
		return nil
	}
	backup := path + ".bak"
	if _, err := os.Stat(backup); err == nil {
		return fmt.Errorf("refusing to overwrite existing %s; move it aside and run the upgrade again", backup)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect %s: %w", backup, err)
	}
	candidate := path + ".upgrade"
	if err := writeAtomic(candidate, up.Data); err != nil {
		return err
	}
	defer func() { _ = os.Remove(candidate) }()
	if _, err := env.load(candidate); err != nil {
		return fmt.Errorf("upgraded config failed strict validation; %s is unchanged: %w", path, err)
	}
	if err := writeNewFile(backup, original); err != nil {
		return err
	}
	if err := os.Rename(candidate, path); err != nil {
		return fmt.Errorf("install upgraded config %s (previous file saved as %s): %w", path, backup, err)
	}
	cfg, err := env.load(path)
	if err != nil {
		return err
	}
	outf(stdout, "upgraded %s from schema_version %d to %d; previous file saved as %s\n", path, up.From, up.To, backup)
	writeReport(stdout, cfg)
	return nil
}

// writeNewFile writes data to a path that must not exist yet.
func writeNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %s: %w", path, err)
	}
	return f.Close()
}

// outf and outln write a report line; a failed write to the terminal is not
// something a subcommand can act on.
func outf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
func outln(w io.Writer, a ...any)               { _, _ = fmt.Fprintln(w, a...) }

func writeReport(out io.Writer, cfg Config) {
	outln(out, "browser origin: derived from each request")
	outln(out, "passkey RP ID: derived from each secure browser origin")
	outf(out, "application listener: %s\n", cfg.Server.Listen)
	outf(out, "TLS owner: %s\n", cfg.Server.TLS.Mode)
	if cfg.Server.TLS.Mode == TLSModeACME {
		outf(out, "ACME hostname: %s\n", cfg.Server.TLS.Hostname)
		outf(out, "ACME HTTP listener: %s\n", cfg.Server.TLS.HTTPListen)
		outln(out, "required host ports: the host-network container binds TCP 80 and 443 directly")
	}
	if len(cfg.Server.Proxy.TrustedCIDRs) != 0 {
		outf(out, "trusted client-IP proxy CIDRs: %s\n", prefixesString(cfg.Server.Proxy.TrustedCIDRs))
	}
	if cfg.Server.TLS.Mode == TLSModeOff {
		outln(out, "security warning: plaintext HTTP; use only for local development or an explicitly accepted LAN profile")
	}
}

func prefixesString(prefixes []netip.Prefix) string {
	values := make([]string, len(prefixes))
	for i, p := range prefixes {
		values[i] = p.String()
	}
	return strings.Join(values, ", ")
}

func runHealthcheck(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("lumilio-server config healthcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", "", "complete runtime TOML manifest")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*path) == "" {
		return errors.New("config healthcheck requires --config <path>")
	}
	cfg, err := Load(strings.TrimSpace(*path))
	if err != nil {
		return err
	}
	if err := checkRuntimeHealth(cfg.Server); err != nil {
		return err
	}
	outln(stdout, "ready")
	return nil
}

// checkRuntimeHealth bounds the whole request by the client timeout; no
// context is made here (bounded-waits), and TODO(port): the old check also
// carried a 5 s context, which the client timeout equals.
func checkRuntimeHealth(server ServerConfig) error {
	dial, err := localDialAddress(server.Listen)
	if err != nil {
		return err
	}
	url := "http://" + dial + "/api/v1/health/ready"
	transport := &http.Transport{}
	if server.TLS.Mode == TLSModeACME {
		url = "https://" + server.TLS.Hostname + "/api/v1/health/ready"
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: server.TLS.Hostname}
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, dial)
		}
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("readiness request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readiness returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func localDialAddress(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	ip := net.ParseIP(host)
	if host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}
