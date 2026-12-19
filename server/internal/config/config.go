package config

import (
	"net/netip"
	"time"
)

// Config is the fully resolved, runtime-immutable configuration. It is made
// only by Load or Parse. It keeps no queue path (DESIGN 4.1): Ignored names
// the keys the server validated and does not use, for the startup log.
type Config struct {
	SchemaVersion   int
	ManifestPath    string
	ManifestSHA256  string
	Environment     string
	Database        DatabaseConfig
	Server          ServerConfig
	Logging         LoggingConfig
	Storage         StorageConfig
	RepositoryScan  RepositoryScanConfig
	RepositoryTrash RepositoryTrashConfig
	Auth            AuthConfig
	Transcode       TranscodeConfig
	Lumen           LumenConfig
	Tools           ToolsConfig
	Execution       ExecutionConfig
	Ignored         []string
}

type DatabaseConfig struct {
	// Path is the catalog SQLite file.
	Path string
}

type ServerConfig struct {
	Listen             string
	CORSAllowedOrigins []string
	WebRoot            string
	TLS                TLSConfig
	Proxy              ProxyConfig
}

type TLSMode string

const (
	TLSModeOff  TLSMode = "off"
	TLSModeACME TLSMode = "acme"
)

type TLSConfig struct {
	Mode        TLSMode
	Hostname    string
	HTTPListen  string
	Email       string
	StoragePath string
}

type ProxyConfig struct {
	TrustedCIDRs []netip.Prefix
}

// IsTrusted reports whether ip falls in a trusted proxy prefix.
func (c ProxyConfig) IsTrusted(ip netip.Addr) bool {
	for _, prefix := range c.TrustedCIDRs {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

type LoggingConfig struct {
	Level                  string
	LogDir                 string
	ConsoleFormat          string
	FileFormat             string
	RepositoryAuditVerbose bool
}

type StorageConfig struct {
	Path           string
	CloudStatePath string
	BackupsPath    string
}

type RepositoryScanConfig struct {
	IntervalSeconds int
	SettleSeconds   int
}

type RepositoryTrashConfig struct {
	RetentionDays int
}

type AuthConfig struct {
	SecretKeyFile   string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	MediaTokenTTL   time.Duration
	Passkey         PasskeyConfig
	RateLimit       AuthRateLimitConfig
}

type PasskeyConfig struct {
	Enabled bool
	Name    string
}

type AuthRateLimitConfig struct {
	IPAttempts      int
	SubjectAttempts int
	Window          time.Duration
	Lockout         time.Duration
	MaxEntries      int
}

type TranscodeConfig struct{ HardwareAccel string }

type ToolsConfig struct {
	ExifToolPath string
	FFmpegPath   string
	FFprobePath  string
}

type ExecutionConfig struct {
	CPU                  int
	DiskIO               int
	ImageCodec           int
	VideoCodec           int
	Inference            int
	MemoryMiB            int64
	MacroWorkers         int
	MaxWaiting           int
	FFmpegThreads        int
	FFmpegSoftwarePreset string
}

type LumenConfig struct {
	DiscoveryEnabled     bool
	DiscoveryMDNSEnabled bool
	DiscoveryHubURL      string
	DiscoveryStaticNodes []string
	DiscoveryServiceType string
	DiscoveryDomain      string
	DeploymentID         string
	ResolveTimeout       time.Duration
	ConnectTimeout       time.Duration
	ScanInterval         time.Duration
}

// Closed manifest value sets: one list for validation and for the profiles.
var (
	environmentValues   = []string{"development", "production", "test"}
	tlsModeValues       = []string{string(TLSModeOff), string(TLSModeACME)}
	logLevelValues      = []string{"debug", "info", "warn", "error"}
	logFormatValues     = []string{"console", "json"}
	hardwareAccelValues = []string{"auto", "vaapi", "nvenc", "qsv", "videotoolbox", "none"}
	presetValues        = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium"}
)
