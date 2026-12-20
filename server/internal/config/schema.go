package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
)

// keyDocs is the editor documentation of every manifest key and section,
// keyed by dotted path. JSONSchema carries it as each property's
// description; a test holds the key set equal to the manifest's.
var keyDocs = map[string]string{
	"schema_version": "Manifest format version. This server reads exactly 1.",
	"environment":    "Deployment environment, shown in the server settings.",

	"database":      "The SQLite catalog.",
	"database.path": "Catalog file. A relative path resolves from the manifest's directory. Must be outside storage.path and storage.backups_path; \":memory:\" is refused.",

	"server":                      "The HTTP listener and the browser origins it trusts.",
	"server.listen":               "Address the HTTP listener binds, as host:port (not a URL). The server speaks plain HTTP; put a reverse proxy in front of it for HTTPS.",
	"server.cors_allowed_origins": "Extra browser origins allowed to make credentialed cross-origin requests, each an exact http(s) origin with no path. Leave empty when the web client is served by this server.",
	"server.proxy":                "The reverse proxies in front of the server.",
	"server.proxy.trusted_cidrs":  "Address ranges of the reverse proxies whose Forwarded, X-Forwarded-Proto, X-Forwarded-Host and X-Forwarded-For headers are believed. Those headers from any other peer are ignored and logged. A range covering a whole address family (0.0.0.0/0, ::/0) is refused.",

	"logging":                          "Log output to stdout and to files.",
	"logging.level":                    "Lowest level written to both outputs.",
	"logging.dir":                      "Directory of the log files. A relative path resolves from the manifest's directory. Must be outside storage.path.",
	"logging.console_format":           "Encoding of the stdout log.",
	"logging.file_format":              "Encoding of the log files.",
	"logging.repository_audit_verbose": "Accepted and currently has no effect.",

	"storage":                  "Where media and the server's private state live.",
	"storage.path":             "The default Storage Location: the directory that holds Repositories and their originals. A relative path resolves from the manifest's directory.",
	"storage.cloud_state_path": "Directory of cloud provider sessions (iCloud import). Must be outside storage.path.",
	"storage.backups_path":     "Directory of catalog backups. Must be outside storage.path.",

	"repository_scan":                  "Repository scanning.",
	"repository_scan.interval_seconds": "Seconds between scans of each Repository.",
	"repository_scan.settle_seconds":   "Seconds a file must stay unchanged before a scan takes it.",

	"repository_trash":                "The trash inside each Repository.",
	"repository_trash.retention_days": "Days a deleted file stays in its Repository's trash before it is removed for good.",

	"auth":                   "Sign-in, tokens and rate limits.",
	"auth.secret_key_file":   "Path of the file that holds the token-signing key; the key itself never goes in the manifest. A relative path resolves from the manifest's directory. Must be outside storage.path.",
	"auth.access_token_ttl":  "Access token lifetime, as a Go duration such as \"15m\".",
	"auth.refresh_token_ttl": "Refresh token lifetime, and so how long a session lasts without sign-in, as a Go duration such as \"168h\".",
	"auth.media_token_ttl":   "Lifetime of the short-lived tokens in media URLs, as a Go duration.",

	"auth.passkey":         "Passkeys (WebAuthn).",
	"auth.passkey.enabled": "Offer passkeys. The server offers them only to a browser origin that is https on a domain name, or http://localhost.",
	"auth.passkey.name":    "Name the browser shows in its passkey prompt.",

	"auth.rate_limit":                  "Limits on failed sign-in attempts.",
	"auth.rate_limit.ip_attempts":      "Failed attempts allowed from one client address within one window.",
	"auth.rate_limit.subject_attempts": "Failed attempts allowed for one account within one window.",
	"auth.rate_limit.window":           "Window over which failed attempts are counted, as a Go duration.",
	"auth.rate_limit.lockout":          "How long an address or account stays locked once it runs out of attempts, as a Go duration.",
	"auth.rate_limit.max_entries":      "Most addresses and accounts the limiter tracks in memory.",

	"transcode":                "Video transcoding.",
	"transcode.hardware_accel": "Hardware video acceleration. \"auto\" picks VideoToolbox on macOS, VA-API when a render node exists, and software otherwise.",

	"lumen":                        "Discovery of the Lumen Intelligence nodes that run inference.",
	"lumen.discovery_enabled":      "Look for Lumen Intelligence nodes at all. When true, at least one of mDNS, a hub URL or a static node is required.",
	"lumen.discovery_mdns_enabled": "Find nodes with mDNS on the local network. Containers usually need host networking for it.",
	"lumen.discovery_hub_url":      "Absolute http(s) URL of a discovery hub, or empty for none.",
	"lumen.discovery_static_nodes": "Nodes to use whatever discovery finds, each as host:port.",
	"lumen.discovery_service_type": "DNS-SD service type to browse, such as \"_homenative._tcp\".",
	"lumen.discovery_domain":       "mDNS domain to browse, usually \"local\".",
	"lumen.deployment_id":          "Name of this deployment in node logs and node selection.",
	"lumen.resolve_timeout":        "Timeout of one mDNS query, as a Go duration.",
	"lumen.connect_timeout":        "How long the server waits for a node to describe what it offers, as a Go duration.",
	"lumen.scan_interval":          "Interval between mDNS scans, as a Go duration.",

	"tools":               "External programs.",
	"tools.exiftool_path": "exiftool. A bare name is looked up on PATH; a path relative to the manifest's directory or an absolute path is used as is.",
	"tools.ffmpeg_path":   "ffmpeg, found by the same rule as tools.exiftool_path.",
	"tools.ffprobe_path":  "ffprobe, found by the same rule as tools.exiftool_path.",

	"execution":                        "Budgets of background processing. At least one of cpu, image_codec, video_codec and inference must be positive.",
	"execution.cpu":                    "Concurrent CPU-heavy processing steps. 0 leaves CPU unbounded.",
	"execution.disk_io":                "Concurrent disk-heavy processing steps. 0 leaves disk IO unbounded.",
	"execution.image_codec":            "Concurrent image decodes and encodes. 0 leaves them unbounded.",
	"execution.video_codec":            "Concurrent video decodes and transcodes. 0 leaves them unbounded.",
	"execution.inference":              "Concurrent inference requests. 0 leaves them unbounded.",
	"execution.memory_mib":             "Memory, in MiB, that running processing steps may claim together.",
	"execution.macro_workers":          "Background workers. The server derives a width from the budgets when this is below 2, but the manifest must give at least 2.",
	"execution.max_waiting":            "Most admitted steps waiting for a budget at once.",
	"execution.ffmpeg_threads":         "Threads of one ffmpeg process. Must not exceed execution.cpu when cpu is positive.",
	"execution.ffmpeg_software_preset": "libx264 preset of software transcodes, listed from fastest to slowest.",
}

// closedValues are the keys whose value is one of a fixed set: the lists
// resolveManifest validates against.
var closedValues = map[string][]string{
	"environment":                      environmentValues,
	"logging.level":                    logLevelValues,
	"logging.console_format":           logFormatValues,
	"logging.file_format":              logFormatValues,
	"transcode.hardware_accel":         hardwareAccelValues,
	"execution.ffmpeg_software_preset": presetValues,
}

// integerMinimums are the lower bounds resolveManifest enforces on integer
// keys.
var integerMinimums = map[string]int64{
	"repository_scan.interval_seconds": 1,
	"repository_scan.settle_seconds":   1,
	"repository_trash.retention_days":  1,
	"auth.rate_limit.ip_attempts":      1,
	"auth.rate_limit.subject_attempts": 1,
	"auth.rate_limit.max_entries":      1,
	"execution.cpu":                    0,
	"execution.disk_io":                0,
	"execution.image_codec":            0,
	"execution.video_codec":            0,
	"execution.inference":              0,
	"execution.memory_mib":             64,
	"execution.macro_workers":          2,
	"execution.max_waiting":            1,
	"execution.ffmpeg_threads":         1,
}

// JSONSchema renders the manifest's JSON Schema (draft 2020-12), published
// at SchemaID for TOML editors. It states what one key can: presence, type,
// closed value sets and integer minimums. Rules across keys, path
// containment and value formats stay with `config validate`. The loader
// trims and lower-cases closed values before it checks them; the schema
// lists the lower-case spelling only.
func JSONSchema() ([]byte, error) {
	root := object{
		{"$schema", "https://json-schema.org/draft/2020-12/schema"},
		{"$id", SchemaID},
		{"title", fmt.Sprintf("Lumilio Photos server manifest, schema v%d", SchemaVersion)},
		{"description", "The complete runtime configuration of lumilio-server. Every key is required: " +
			"the server has no defaults, reads no environment variables and searches for no file. " +
			"`lumilio-server config validate --config <file>` checks what this schema cannot."},
	}
	body, err := sectionSchema(reflect.TypeOf(manifest{}), "")
	if err != nil {
		return nil, err
	}
	root = append(root, body...)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, fmt.Errorf("encode manifest schema: %w", err)
	}
	return out.Bytes(), nil
}

func sectionSchema(t reflect.Type, prefix string) (object, error) {
	props := object{}
	required := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		key := t.Field(i).Tag.Get("toml")
		path := prefix + key
		doc, ok := keyDocs[path]
		if !ok {
			return nil, fmt.Errorf("manifest key %s has no documentation in keyDocs", path)
		}
		ft := t.Field(i).Type.Elem()
		var prop object
		if ft.Kind() == reflect.Struct {
			sub, err := sectionSchema(ft, path+".")
			if err != nil {
				return nil, err
			}
			prop = append(object{{"description", doc}}, sub...)
		} else {
			leaf, err := leafSchema(ft, path)
			if err != nil {
				return nil, err
			}
			prop = append(object{{"description", doc}}, leaf...)
		}
		props = append(props, member{key, prop})
		required = append(required, key)
	}
	return object{
		{"type", "object"},
		{"properties", props},
		{"required", required},
		{"additionalProperties", false},
	}, nil
}

func leafSchema(t reflect.Type, path string) (object, error) {
	if path == "schema_version" {
		return object{{"type", "integer"}, {"const", SchemaVersion}}, nil
	}
	k := t.Kind()
	if k == reflect.String {
		if values, ok := closedValues[path]; ok {
			return object{{"type", "string"}, {"enum", values}}, nil
		}
		return object{{"type", "string"}}, nil
	}
	if k == reflect.Bool {
		return object{{"type", "boolean"}}, nil
	}
	if k == reflect.Int || k == reflect.Int64 {
		s := object{{"type", "integer"}}
		if minimum, ok := integerMinimums[path]; ok {
			s = append(s, member{"minimum", minimum})
		}
		return s, nil
	}
	if k == reflect.Slice {
		if t.Elem().Kind() != reflect.String {
			return nil, fmt.Errorf("manifest key %s: unsupported array element %s", path, t.Elem().Kind())
		}
		return object{{"type", "array"}, {"items", object{{"type", "string"}}}}, nil
	}
	return nil, fmt.Errorf("manifest key %s: unsupported kind %s", path, t.Kind())
}

// object is a JSON object that keeps its members in order, so the schema
// lists keys as the manifest declares them.
type object []member

type member struct {
	Key   string
	Value any
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.Key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		var v bytes.Buffer
		enc := json.NewEncoder(&v)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(m.Value); err != nil {
			return nil, err
		}
		b.Write(bytes.TrimRight(v.Bytes(), "\n"))
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}
