package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// ProfileName is the stable identity of one deployment shape. Names marked
// Operator below are also `config init --profile` values, so renaming
// one breaks a documented command line.
type ProfileName string

const (
	ProfileDev            ProfileName = "dev"
	ProfileDesktopLocal   ProfileName = "desktop-local"
	ProfileDesktopLANHTTP ProfileName = "desktop-lan-http"
	ProfileDockerHTTP     ProfileName = "docker-http"
	ProfileDockerCaddy    ProfileName = "docker-caddy"
)

// ProfileInputs are the values an operator supplies for a profile that cannot
// be fully determined in advance. They are one-shot generation inputs and never
// runtime overrides: the generated manifest is complete on its own.
type ProfileInputs struct {
	Listen            string
	TrustedProxyCIDRs []string
	StateDir          string
	StorageDir        string
	// HardwareAccel replaces the profile's transcode.hardware_accel.
	HardwareAccel string
}

// Profile is one fully-specified point in the deployment matrix. Because TOML
// comments cannot express legality that spans keys, a complete valid manifest
// per scenario is what actually documents the matrix; Notes carries the
// cross-field reasoning that no single key can own.
type Profile struct {
	Name ProfileName
	// Path names the profile's example manifest.
	Path string
	// Summary is the one-line headline in the generated file.
	Summary string
	// Scenario points back at the plan section this profile implements.
	Scenario string
	// Notes are the header comment lines: invariants, warnings, and the
	// operational preconditions that are not visible in any single key.
	Notes []string
	// Operator marks profiles `config init` will generate. The rest
	// document shapes compiled by the Desktop host.
	Operator bool
	// Defaults supply placeholder inputs when generating the example file.
	Defaults ProfileInputs

	build func(ProfileInputs) manifest
}

// Profiles returns every deployment shape in documentation order.
func Profiles() []Profile { return append([]Profile(nil), profileTable...) }

// ProfileByName resolves one profile by its stable name.
func ProfileByName(name ProfileName) (Profile, bool) {
	for _, profile := range profileTable {
		if profile.Name == name {
			return profile, true
		}
	}
	return Profile{}, false
}

// ProfileNames lists the names `config init` accepts.
func ProfileNames(operatorOnly bool) []string {
	var names []string
	for _, profile := range profileTable {
		if operatorOnly && !profile.Operator {
			continue
		}
		names = append(names, string(profile.Name))
	}
	return names
}

// Build renders this profile into a complete manifest, then proves it through
// the same presence check and resolver the runtime loader uses. A profile can
// therefore never emit a manifest the server would reject.
func (p Profile) Build(inputs ProfileInputs) (manifest, error) {
	if strings.TrimSpace(inputs.Listen) == "" {
		inputs.Listen = p.Defaults.Listen
	}
	if len(inputs.TrustedProxyCIDRs) == 0 {
		inputs.TrustedProxyCIDRs = p.Defaults.TrustedProxyCIDRs
	}
	if strings.TrimSpace(inputs.StateDir) == "" {
		inputs.StateDir = p.Defaults.StateDir
	}
	if strings.TrimSpace(inputs.StorageDir) == "" {
		inputs.StorageDir = p.Defaults.StorageDir
	}

	raw := p.build(inputs)
	problems := validateManifestPresence(raw)
	if len(problems) == 0 {
		_, problems = resolveManifest(raw, "/")
	}
	if len(problems) != 0 {
		return manifest{}, fmt.Errorf("profile %s: %w", p.Name, invalidManifest(problems))
	}
	return raw, nil
}

func ptr[T any](value T) *T { return &value }

// layout is the set of paths that move together between a development tree, a
// Desktop app-data directory, and a container volume.
type layout struct {
	database   string
	logs       string
	storage    string
	cloudState string
	backups    string
	secretKey  string
}

// dirLayout keeps the state under stateDir and the media in storageDir; an
// empty one is the container's volume (/data/app-state, /data/storage).
func dirLayout(stateDir, storageDir string) layout {
	stateDir = strings.TrimRight(strings.TrimSpace(stateDir), "/")
	if stateDir == "" {
		stateDir = "/data/app-state"
	}
	storageDir = strings.TrimRight(strings.TrimSpace(storageDir), "/")
	if storageDir == "" {
		storageDir = "/data/storage"
	}
	return layout{
		database:   stateDir + "/library.sqlite3",
		logs:       stateDir + "/logs",
		storage:    storageDir,
		cloudState: stateDir + "/cloud",
		backups:    stateDir + "/backups",
		secretKey:  stateDir + "/secrets/lumilio_secret_key",
	}
}

// baseManifest holds every value that does not vary with the network shape.
// Profiles then override only what their scenario actually changes, which keeps
// the diff between two example files equal to the difference between the two
// deployments.
func baseManifest(environment string, deploymentID string, logLevel string, l layout) manifest {
	return manifest{
		SchemaVersion: ptr(SchemaVersion),
		Environment:   ptr(environment),
		Database:      &databaseManifest{Path: ptr(l.database)},
		Server: &serverManifest{
			Listen:             ptr("127.0.0.1:6680"),
			CORSAllowedOrigins: ptr([]string{}),
			Proxy: &proxyManifest{
				TrustedCIDRs: ptr([]string{}),
			},
		},
		Logging: &loggingManifest{
			Level:                  ptr(logLevel),
			Dir:                    ptr(l.logs),
			ConsoleFormat:          ptr("console"),
			FileFormat:             ptr("json"),
			RepositoryAuditVerbose: ptr(false),
		},
		Storage: &storageManifest{
			Path:           ptr(l.storage),
			CloudStatePath: ptr(l.cloudState),
			BackupsPath:    ptr(l.backups),
		},
		RepositoryScan: &repositoryScanManifest{
			IntervalSeconds: ptr(300),
			SettleSeconds:   ptr(5),
		},
		RepositoryTrash: &repositoryTrashManifest{
			RetentionDays: ptr(30),
		},
		Auth: &authManifest{
			SecretKeyFile:   ptr(l.secretKey),
			AccessTokenTTL:  ptr("15m"),
			RefreshTokenTTL: ptr("168h"),
			MediaTokenTTL:   ptr("10m"),
			Passkey: &passkeyManifest{
				Enabled: ptr(true),
				Name:    ptr("Lumilio Photos"),
			},
			RateLimit: &authRateLimitManifest{
				IPAttempts:      ptr(60),
				SubjectAttempts: ptr(8),
				Window:          ptr("1m"),
				Lockout:         ptr("5m"),
				MaxEntries:      ptr(10000),
			},
		},
		Transcode: &transcodeManifest{HardwareAccel: ptr("auto")},
		Lumen: &lumenManifest{
			DiscoveryEnabled:     ptr(true),
			DiscoveryMDNSEnabled: ptr(true),
			DiscoveryHubURL:      ptr(""),
			DiscoveryStaticNodes: ptr([]string{}),
			DiscoveryServiceType: ptr("_homenative._tcp"),
			DiscoveryDomain:      ptr("local"),
			DeploymentID:         ptr(deploymentID),
			ResolveTimeout:       ptr("3s"),
			ConnectTimeout:       ptr("3s"),
			ScanInterval:         ptr("30s"),
		},
		Tools: &toolsManifest{
			ExifToolPath: ptr("exiftool"),
			FFmpegPath:   ptr("ffmpeg"),
			FFprobePath:  ptr("ffprobe"),
		},
		Execution: &executionManifest{
			CPU:                  ptr(3),
			DiskIO:               ptr(4),
			ImageCodec:           ptr(2),
			VideoCodec:           ptr(1),
			Inference:            ptr(2),
			MemoryMiB:            ptr(int64(768)),
			MacroWorkers:         ptr(16),
			MaxWaiting:           ptr(256),
			FFmpegThreads:        ptr(3),
			FFmpegSoftwarePreset: ptr("veryfast"),
		},
	}
}

// desktopExample stands in for the directories the desktop app chooses.
var desktopExample = ProfileInputs{
	Listen:     "127.0.0.1:6680",
	StateDir:   "/Users/example/Library/Application Support/photos.lumilio.app/server/state",
	StorageDir: "/Users/example/Pictures/Lumilio Photos",
}

func desktopBase(inputs ProfileInputs) manifest {
	m := baseManifest("production", "desktop", "info", dirLayout(inputs.StateDir, inputs.StorageDir))
	// A Lumi node on the same machine listens on loopback; mDNS finds the ones
	// on the local network, and the client routes each task across both.
	m.Lumen.DiscoveryStaticNodes = ptr([]string{"127.0.0.1:50051"})
	return m
}

func dockerBase(inputs ProfileInputs) manifest {
	return baseManifest("production", "container", "info", dirLayout(inputs.StateDir, inputs.StorageDir))
}

var profileTable = []Profile{
	{
		Name:     ProfileDev,
		Path:     "dev/server.toml",
		Summary:  "Local development behind the development proxy.",
		Scenario: "dynamic request origin development",
		Operator: true,
		Notes: []string{
			"`task dev` serves the client and the API on one origin, http://localhost:6657,",
			"and keeps the API on 127.0.0.1:6680. Browser origin and passkey identity come",
			"from each request.",
		},
		Defaults: ProfileInputs{StateDir: "../state", StorageDir: "../storage"},
		build: func(inputs ProfileInputs) manifest {
			m := baseManifest("development", "local", "debug", dirLayout(inputs.StateDir, inputs.StorageDir))
			m.Server.Proxy.TrustedCIDRs = ptr([]string{"127.0.0.1/32", "::1/128"})
			return m
		},
	},
	{
		Name:     ProfileDesktopLocal,
		Path:     "desktop/local.toml",
		Summary:  "Desktop default: reachable only from this machine.",
		Scenario: "dynamic request origin desktop local",
		Operator: true,
		Notes: []string{
			"The desktop app writes this file at every start and runs the server as its",
			"child process; an edit here lasts until the next start. The listener is",
			"loopback-only.",
		},
		Defaults: desktopExample,
		build: func(inputs ProfileInputs) manifest {
			m := desktopBase(inputs)
			m.Server.Listen = ptr(inputs.Listen)
			m.Server.Proxy.TrustedCIDRs = ptr([]string{"127.0.0.1/32", "::1/128"})
			return m
		},
	},
	{
		Name:     ProfileDesktopLANHTTP,
		Path:     "desktop/lan-http.toml",
		Summary:  "Desktop LAN sharing over plaintext HTTP.",
		Scenario: "dynamic request origin desktop LAN",
		Notes: []string{
			"The listener accepts LAN connections. HTTP remains available for password and",
			"TOTP, while passkeys become available automatically on a valid HTTPS hostname.",
		},
		Defaults: desktopExample,
		build: func(inputs ProfileInputs) manifest {
			m := desktopBase(inputs)
			m.Server.Listen = ptr("0.0.0.0:6680")
			return m
		},
	},
	{
		Name:     ProfileDockerHTTP,
		Path:     "docker/http.toml",
		Summary:  "Docker default: host-network HTTP on port 6680.",
		Scenario: "zero-configuration Docker HTTP",
		Operator: true,
		Notes: []string{
			"This complete manifest is embedded in the image. No domain, public URL,",
			"certificate, or reverse proxy is required before first use.",
		},
		Defaults: ProfileInputs{Listen: ":6680"},
		build: func(inputs ProfileInputs) manifest {
			m := dockerBase(inputs)
			m.Server.Listen = ptr(inputs.Listen)
			m.Server.Proxy.TrustedCIDRs = ptr(append([]string(nil), inputs.TrustedProxyCIDRs...))
			return m
		},
	},
	{
		Name:     ProfileDockerCaddy,
		Path:     "docker/caddy.toml",
		Summary:  "Docker behind the bundled same-host Caddy proxy.",
		Scenario: "optional Caddy HTTPS",
		Operator: true,
		Notes: []string{
			"Lumilio listens only on loopback so public HTTP cannot bypass Caddy.",
			"Caddy supplies the request-facing host and scheme through standard headers.",
		},
		build: func(inputs ProfileInputs) manifest {
			m := dockerBase(inputs)
			m.Server.Listen = ptr("127.0.0.1:6680")
			m.Server.Proxy.TrustedCIDRs = ptr([]string{"127.0.0.1/32", "::1/128"})
			return m
		},
	},
}

// validateOperatorInputs rejects flag combinations that name a value the chosen
// profile has no place to put, which is friendlier than silently ignoring it.
func validateOperatorInputs(name ProfileName, inputs ProfileInputs) error {
	if a := inputs.HardwareAccel; a != "" && !slices.Contains(hardwareAccelValues, a) {
		return fmt.Errorf("--hardware-accel %q is not one of %s", a, strings.Join(hardwareAccelValues, ", "))
	}
	switch name {
	case ProfileDev:
		if strings.TrimSpace(inputs.Listen) != "" {
			return errors.New("dev owns its loopback listener and does not accept --listen")
		}
	case ProfileDockerHTTP:
		// Every operator input has a place in docker-http.
	case ProfileDockerCaddy:
		if strings.TrimSpace(inputs.Listen) != "" || len(inputs.TrustedProxyCIDRs) > 0 {
			return errors.New("docker-caddy owns its loopback listener and the Caddy peer it trusts, and accepts neither --listen nor --trusted-proxy")
		}
	case ProfileDesktopLocal:
		if strings.TrimSpace(inputs.StateDir) == "" || strings.TrimSpace(inputs.StorageDir) == "" {
			return errors.New("desktop-local has no default directories and requires --state-dir and --storage-dir")
		}
		if len(inputs.TrustedProxyCIDRs) > 0 {
			return errors.New("desktop-local trusts only this machine and does not accept --trusted-proxy")
		}
		if listen := strings.TrimSpace(inputs.Listen); listen != "" && !isLoopback(listen) {
			return fmt.Errorf("desktop-local listens on a loopback address only, not %q", listen)
		}
	case ProfileDesktopLANHTTP:
		// Not an operator profile: GenerateManifest refuses it first.
	}
	return nil
}

func isLoopback(listen string) bool {
	addr, err := netip.ParseAddrPort(listen)
	return err == nil && addr.Addr().IsLoopback()
}

// GenerateManifest returns a complete manifest for one operator profile,
// proved through the same presence check and resolver the loader uses.
func GenerateManifest(name ProfileName, inputs ProfileInputs) ([]byte, error) {
	profile, ok := ProfileByName(name)
	if !ok {
		return nil, fmt.Errorf("unsupported config init profile %q (want one of %s)", name, strings.Join(ProfileNames(true), ", "))
	}
	if !profile.Operator {
		return nil, fmt.Errorf("profile %q is a desktop host's shape, which the host writes itself, not one config init produces (want one of %s)", name, strings.Join(ProfileNames(true), ", "))
	}
	if err := validateOperatorInputs(name, inputs); err != nil {
		return nil, err
	}
	raw, err := profile.Build(inputs)
	if err != nil {
		return nil, err
	}
	if inputs.HardwareAccel != "" {
		raw.Transcode.HardwareAccel = &inputs.HardwareAccel
	}
	return encodeProfile(profile, raw, SchemaID)
}
