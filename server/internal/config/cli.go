package config

import (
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

	"lumilio.dev/server/internal/native/hostfs"
)

// RunCLI runs one `config` subcommand: init, validate or healthcheck. args
// are those after the word `config`. init is the only writer of a manifest
// (INV-06); Load and the server reach none of it.
func RunCLI(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: lumilio-server config <init|validate|healthcheck> [options]")
	}
	switch args[0] {
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "healthcheck":
		return runHealthcheck(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown config command %q (want init, validate or healthcheck)", args[0])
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
	profile := flags.String("profile", "", strings.Join(ProfileNames(), " or "))
	listen := flags.String("listen", "", "application listener (docker-http, defaults to :6680; desktop-local, a loopback address, defaults to 127.0.0.1:6680; desktop-lan-http defaults to 0.0.0.0:6680)")
	output := flags.String("output", "", "destination server.toml")
	force := flags.Bool("force", false, "replace an existing output file")
	stateDir := flags.String("state-dir", "", "application state path (uses the profile default when empty)")
	storageDir := flags.String("storage-dir", "", "media storage path (uses the profile default when empty)")
	hardwareAccel := flags.String("hardware-accel", "", strings.Join(hardwareAccelValues, ", ")+" (uses the profile default when empty)")
	var trusted repeatedStrings
	flags.Var(&trusted, "trusted-proxy", "proxy CIDR whose forwarded host, scheme and client IP are believed (repeatable)")
	var lumenNodes repeatedStrings
	flags.Var(&lumenNodes, "lumen-node", "host:port of a Lumi node that discovery does not find (repeatable)")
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
		Listen:            strings.TrimSpace(*listen),
		TrustedProxyCIDRs: trusted,
		StateDir:          strings.TrimSpace(*stateDir),
		StorageDir:        strings.TrimSpace(*storageDir),
		LumenNodes:        lumenNodes,
		HardwareAccel:     strings.TrimSpace(*hardwareAccel),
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
	if err := hostfs.ApplyFileMode(tmpPath, 0o600); err != nil {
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

// outf and outln write a report line; a failed write to the terminal is not
// something a subcommand can act on.
func outf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
func outln(w io.Writer, a ...any)               { _, _ = fmt.Fprintln(w, a...) }

func writeReport(out io.Writer, cfg Config) {
	outln(out, "browser origin: derived from each request")
	outln(out, "passkey RP ID: derived from each secure browser origin")
	outf(out, "application listener: %s\n", cfg.Server.Listen)
	if len(cfg.Server.Proxy.TrustedCIDRs) != 0 {
		outf(out, "trusted proxy CIDRs (forwarded host, scheme and client IP): %s\n", prefixesString(cfg.Server.Proxy.TrustedCIDRs))
	}
	outln(out, "security warning: the listener speaks plaintext HTTP; outside local development or an accepted LAN, put an HTTPS reverse proxy in front of it")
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

// checkRuntimeHealth probes the readiness route over plain HTTP on the
// listener's local address. The client timeout bounds the whole request; no
// context is made here (bounded-waits).
func checkRuntimeHealth(server ServerConfig) error {
	dial, err := localDialAddress(server.Listen)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+dial+"/api/v1/health/ready", nil)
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
