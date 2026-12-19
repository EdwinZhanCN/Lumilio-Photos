// Package config loads the TOML manifest strictly and carries the `config`
// subcommands (DESIGN 4.1, INV-04, INV-05, INV-06).
package config

import (
	"fmt"
	"reflect"
	"strings"
)

// SchemaVersion is the manifest version this build reads and writes.
const SchemaVersion = 1

// SchemaID is the published identity of the manifest schema, written as the
// `#:schema` directive of a generated manifest.
const SchemaID = "https://lumilio.org/schema/lumilio-server-v1.schema.json"

// QueuePathKey is the one manifest key of a mechanism this server does not
// have (DESIGN 4.1, 7.2): validated, then ignored.
const QueuePathKey = "database.queue_path"

// manifest uses a pointer for every value so an omitted key is distinct from
// a configured false, zero, empty string or empty array. Decoding with
// DisallowUnknownFields makes every extra key an error.
type manifest struct {
	SchemaVersion   *int                     `toml:"schema_version"`
	Environment     *string                  `toml:"environment"`
	Database        *databaseManifest        `toml:"database"`
	Server          *serverManifest          `toml:"server"`
	Logging         *loggingManifest         `toml:"logging"`
	Storage         *storageManifest         `toml:"storage"`
	RepositoryScan  *repositoryScanManifest  `toml:"repository_scan"`
	RepositoryTrash *repositoryTrashManifest `toml:"repository_trash"`
	Auth            *authManifest            `toml:"auth"`
	Transcode       *transcodeManifest       `toml:"transcode"`
	Lumen           *lumenManifest           `toml:"lumen"`
	Tools           *toolsManifest           `toml:"tools"`
	Execution       *executionManifest       `toml:"execution"`
}

type databaseManifest struct {
	Path      *string `toml:"path"`
	QueuePath *string `toml:"queue_path"`
}

type serverManifest struct {
	Listen             *string        `toml:"listen"`
	CORSAllowedOrigins *[]string      `toml:"cors_allowed_origins"`
	WebRoot            *string        `toml:"web_root"`
	TLS                *tlsManifest   `toml:"tls"`
	Proxy              *proxyManifest `toml:"proxy"`
}

type tlsManifest struct {
	Mode        *string `toml:"mode"`
	Hostname    *string `toml:"hostname"`
	HTTPListen  *string `toml:"http_listen"`
	Email       *string `toml:"email"`
	StoragePath *string `toml:"storage_path"`
}

type proxyManifest struct {
	TrustedCIDRs *[]string `toml:"trusted_cidrs"`
}

type loggingManifest struct {
	Level                  *string `toml:"level"`
	Dir                    *string `toml:"dir"`
	ConsoleFormat          *string `toml:"console_format"`
	FileFormat             *string `toml:"file_format"`
	RepositoryAuditVerbose *bool   `toml:"repository_audit_verbose"`
}

type storageManifest struct {
	Path           *string `toml:"path"`
	CloudStatePath *string `toml:"cloud_state_path"`
	BackupsPath    *string `toml:"backups_path"`
}

type repositoryScanManifest struct {
	IntervalSeconds *int `toml:"interval_seconds"`
	SettleSeconds   *int `toml:"settle_seconds"`
}

type repositoryTrashManifest struct {
	RetentionDays *int `toml:"retention_days"`
}

type authManifest struct {
	SecretKeyFile   *string                `toml:"secret_key_file"`
	AccessTokenTTL  *string                `toml:"access_token_ttl"`
	RefreshTokenTTL *string                `toml:"refresh_token_ttl"`
	MediaTokenTTL   *string                `toml:"media_token_ttl"`
	Passkey         *passkeyManifest       `toml:"passkey"`
	RateLimit       *authRateLimitManifest `toml:"rate_limit"`
}

type passkeyManifest struct {
	Enabled *bool   `toml:"enabled"`
	Name    *string `toml:"name"`
}

type authRateLimitManifest struct {
	IPAttempts      *int    `toml:"ip_attempts"`
	SubjectAttempts *int    `toml:"subject_attempts"`
	Window          *string `toml:"window"`
	Lockout         *string `toml:"lockout"`
	MaxEntries      *int    `toml:"max_entries"`
}

type transcodeManifest struct {
	HardwareAccel *string `toml:"hardware_accel"`
}

type lumenManifest struct {
	DiscoveryEnabled     *bool     `toml:"discovery_enabled"`
	DiscoveryMDNSEnabled *bool     `toml:"discovery_mdns_enabled"`
	DiscoveryHubURL      *string   `toml:"discovery_hub_url"`
	DiscoveryStaticNodes *[]string `toml:"discovery_static_nodes"`
	DiscoveryServiceType *string   `toml:"discovery_service_type"`
	DiscoveryDomain      *string   `toml:"discovery_domain"`
	DeploymentID         *string   `toml:"deployment_id"`
	ResolveTimeout       *string   `toml:"resolve_timeout"`
	ConnectTimeout       *string   `toml:"connect_timeout"`
	ScanInterval         *string   `toml:"scan_interval"`
}

type toolsManifest struct {
	ExifToolPath *string `toml:"exiftool_path"`
	FFmpegPath   *string `toml:"ffmpeg_path"`
	FFprobePath  *string `toml:"ffprobe_path"`
}

type executionManifest struct {
	CPU                  *int    `toml:"cpu"`
	DiskIO               *int    `toml:"disk_io"`
	ImageCodec           *int    `toml:"image_codec"`
	VideoCodec           *int    `toml:"video_codec"`
	Inference            *int    `toml:"inference"`
	MemoryMiB            *int64  `toml:"memory_mib"`
	MacroWorkers         *int    `toml:"macro_workers"`
	MaxWaiting           *int    `toml:"max_waiting"`
	FFmpegThreads        *int    `toml:"ffmpeg_threads"`
	FFmpegSoftwarePreset *string `toml:"ffmpeg_software_preset"`
}

// manifestKeys lists every leaf key of the manifest as a dotted path, in
// declaration order. It is derived from the struct, so the key set cannot
// drift from the decoder.
func manifestKeys() []string {
	var keys []string
	walkKeys(reflect.TypeOf(manifest{}), "", &keys)
	return keys
}

func walkKeys(t reflect.Type, prefix string, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		name := t.Field(i).Tag.Get("toml")
		ft := t.Field(i).Type.Elem()
		if ft.Kind() == reflect.Struct {
			walkKeys(ft, prefix+name+".", out)
			continue
		}
		*out = append(*out, prefix+name)
	}
}

// validateManifestPresence reports every key and section the manifest lacks.
func validateManifestPresence(m manifest) []string {
	var p []string
	presence(reflect.ValueOf(m), "", &p)
	return p
}

func presence(v reflect.Value, prefix string, p *[]string) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		name := prefix + t.Field(i).Tag.Get("toml")
		f := v.Field(i)
		isSection := t.Field(i).Type.Elem().Kind() == reflect.Struct
		if f.IsNil() {
			if isSection {
				*p = append(*p, fmt.Sprintf("[%s] is required", name))
			} else {
				*p = append(*p, name+" is required")
			}
			continue
		}
		if isSection {
			presence(f.Elem(), name+".", p)
		}
	}
}

func invalidManifest(p []string) error {
	return fmt.Errorf("invalid runtime manifest: %s", strings.Join(p, "; "))
}
