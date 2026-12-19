package config

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// resolveManifest turns a complete manifest into a Config and the list of
// everything wrong with it. The containment rules (INV-05) run here, over
// every path key including database.queue_path, before the Config exists.
func resolveManifest(m manifest, base string) (Config, []string) {
	var p []string
	if *m.SchemaVersion != SchemaVersion {
		p = append(p, fmt.Sprintf("schema_version must be %d", SchemaVersion))
	}
	environment := normalizedRequired(&p, "environment", *m.Environment)
	requireOneOf(&p, "environment", environment, environmentValues...)

	rawDatabasePath := strings.TrimSpace(*m.Database.Path)
	rawQueuePath := strings.TrimSpace(*m.Database.QueuePath)
	dbPath := resolvePath(base, rawDatabasePath)
	queuePath := resolvePath(base, rawQueuePath)
	requireNonEmpty(&p, "database.path", rawDatabasePath)
	requireNonEmpty(&p, QueuePathKey, rawQueuePath)
	if rawDatabasePath == ":memory:" {
		p = append(p, "database.path must be a persistent filesystem path")
	}
	if rawQueuePath == ":memory:" {
		p = append(p, "database.queue_path must be a persistent filesystem path")
	}
	if dbPath != "" && queuePath != "" && dbPath == queuePath {
		p = append(p, "database.queue_path must differ from database.path")
	}

	server := ServerConfig{
		Listen:  strings.TrimSpace(*m.Server.Listen),
		WebRoot: resolveOptionalPath(base, *m.Server.WebRoot),
		TLS: TLSConfig{
			Mode:        TLSMode(strings.ToLower(strings.TrimSpace(*m.Server.TLS.Mode))),
			Hostname:    normalizeHostname(strings.TrimSpace(*m.Server.TLS.Hostname)),
			HTTPListen:  strings.TrimSpace(*m.Server.TLS.HTTPListen),
			Email:       strings.TrimSpace(*m.Server.TLS.Email),
			StoragePath: resolveOptionalPath(base, *m.Server.TLS.StoragePath),
		},
	}
	validateListenAddress(&p, "server.listen", server.Listen)
	server.CORSAllowedOrigins = normalizeOriginList(&p, "server.cors_allowed_origins", *m.Server.CORSAllowedOrigins)
	requireOneOf(&p, "server.tls.mode", string(server.TLS.Mode), tlsModeValues...)
	server.Proxy.TrustedCIDRs = parseTrustedCIDRs(&p, *m.Server.Proxy.TrustedCIDRs)
	validateNetworkTopology(&p, server)

	logging := LoggingConfig{
		Level:                  strings.ToLower(strings.TrimSpace(*m.Logging.Level)),
		LogDir:                 resolvePath(base, *m.Logging.Dir),
		ConsoleFormat:          strings.ToLower(strings.TrimSpace(*m.Logging.ConsoleFormat)),
		FileFormat:             strings.ToLower(strings.TrimSpace(*m.Logging.FileFormat)),
		RepositoryAuditVerbose: *m.Logging.RepositoryAuditVerbose,
	}
	requireOneOf(&p, "logging.level", logging.Level, logLevelValues...)
	requireNonEmpty(&p, "logging.dir", strings.TrimSpace(*m.Logging.Dir))
	requireOneOf(&p, "logging.console_format", logging.ConsoleFormat, logFormatValues...)
	requireOneOf(&p, "logging.file_format", logging.FileFormat, logFormatValues...)

	storage := StorageConfig{
		Path:           resolvePath(base, *m.Storage.Path),
		CloudStatePath: resolvePath(base, *m.Storage.CloudStatePath),
		BackupsPath:    resolvePath(base, *m.Storage.BackupsPath),
	}
	requireNonEmpty(&p, "storage.path", strings.TrimSpace(*m.Storage.Path))
	requireNonEmpty(&p, "storage.cloud_state_path", strings.TrimSpace(*m.Storage.CloudStatePath))
	requireNonEmpty(&p, "storage.backups_path", strings.TrimSpace(*m.Storage.BackupsPath))

	secretKeyFile := resolvePath(base, *m.Auth.SecretKeyFile)
	requireNonEmpty(&p, "auth.secret_key_file", strings.TrimSpace(*m.Auth.SecretKeyFile))
	containment(&p, storage, dbPath, queuePath, logging.LogDir, secretKeyFile, server.TLS.StoragePath)

	scan := RepositoryScanConfig{IntervalSeconds: *m.RepositoryScan.IntervalSeconds, SettleSeconds: *m.RepositoryScan.SettleSeconds}
	requirePositive(&p, "repository_scan.interval_seconds", scan.IntervalSeconds)
	requirePositive(&p, "repository_scan.settle_seconds", scan.SettleSeconds)
	trash := RepositoryTrashConfig{RetentionDays: *m.RepositoryTrash.RetentionDays}
	requirePositive(&p, "repository_trash.retention_days", trash.RetentionDays)

	auth := AuthConfig{
		SecretKeyFile: secretKeyFile,
		Passkey: PasskeyConfig{
			Enabled: *m.Auth.Passkey.Enabled,
			Name:    strings.TrimSpace(*m.Auth.Passkey.Name),
		},
	}
	requireNonEmpty(&p, "auth.passkey.name", auth.Passkey.Name)
	auth.AccessTokenTTL = parsePositiveDuration(&p, "auth.access_token_ttl", *m.Auth.AccessTokenTTL)
	auth.RefreshTokenTTL = parsePositiveDuration(&p, "auth.refresh_token_ttl", *m.Auth.RefreshTokenTTL)
	auth.MediaTokenTTL = parsePositiveDuration(&p, "auth.media_token_ttl", *m.Auth.MediaTokenTTL)
	auth.RateLimit = AuthRateLimitConfig{
		IPAttempts:      *m.Auth.RateLimit.IPAttempts,
		SubjectAttempts: *m.Auth.RateLimit.SubjectAttempts,
		MaxEntries:      *m.Auth.RateLimit.MaxEntries,
	}
	requirePositive(&p, "auth.rate_limit.ip_attempts", auth.RateLimit.IPAttempts)
	requirePositive(&p, "auth.rate_limit.subject_attempts", auth.RateLimit.SubjectAttempts)
	requirePositive(&p, "auth.rate_limit.max_entries", auth.RateLimit.MaxEntries)
	auth.RateLimit.Window = parsePositiveDuration(&p, "auth.rate_limit.window", *m.Auth.RateLimit.Window)
	auth.RateLimit.Lockout = parsePositiveDuration(&p, "auth.rate_limit.lockout", *m.Auth.RateLimit.Lockout)

	transcode := TranscodeConfig{HardwareAccel: strings.ToLower(strings.TrimSpace(*m.Transcode.HardwareAccel))}
	requireOneOf(&p, "transcode.hardware_accel", transcode.HardwareAccel, hardwareAccelValues...)

	lumen := LumenConfig{
		DiscoveryEnabled:     *m.Lumen.DiscoveryEnabled,
		DiscoveryMDNSEnabled: *m.Lumen.DiscoveryMDNSEnabled,
		DiscoveryHubURL:      strings.TrimSpace(*m.Lumen.DiscoveryHubURL),
		DiscoveryStaticNodes: cleanStrings(*m.Lumen.DiscoveryStaticNodes),
		DiscoveryServiceType: strings.TrimSpace(*m.Lumen.DiscoveryServiceType),
		DiscoveryDomain:      strings.TrimSpace(*m.Lumen.DiscoveryDomain),
		DeploymentID:         strings.TrimSpace(*m.Lumen.DeploymentID),
	}
	requireNonEmpty(&p, "lumen.discovery_service_type", lumen.DiscoveryServiceType)
	requireNonEmpty(&p, "lumen.discovery_domain", lumen.DiscoveryDomain)
	requireNonEmpty(&p, "lumen.deployment_id", lumen.DeploymentID)
	if !validMDNSServiceType(lumen.DiscoveryServiceType) {
		p = append(p, "lumen.discovery_service_type must look like _service._tcp or _service._udp")
	}
	if !validDomainName(lumen.DiscoveryDomain) {
		p = append(p, "lumen.discovery_domain must be a valid domain name")
	}
	lumen.ResolveTimeout = parsePositiveDuration(&p, "lumen.resolve_timeout", *m.Lumen.ResolveTimeout)
	lumen.ConnectTimeout = parsePositiveDuration(&p, "lumen.connect_timeout", *m.Lumen.ConnectTimeout)
	lumen.ScanInterval = parsePositiveDuration(&p, "lumen.scan_interval", *m.Lumen.ScanInterval)
	if lumen.DiscoveryHubURL != "" {
		requireHTTPURL(&p, "lumen.discovery_hub_url", lumen.DiscoveryHubURL)
	}
	for i, node := range lumen.DiscoveryStaticNodes {
		if _, _, err := net.SplitHostPort(node); err != nil {
			p = append(p, fmt.Sprintf("lumen.discovery_static_nodes[%d] must be host:port", i))
		}
	}
	if lumen.DiscoveryEnabled && !lumen.DiscoveryMDNSEnabled && lumen.DiscoveryHubURL == "" && len(lumen.DiscoveryStaticNodes) == 0 {
		p = append(p, "lumen discovery_enabled requires at least one backend")
	}

	tools := ToolsConfig{
		ExifToolPath: resolveCommand(base, *m.Tools.ExifToolPath),
		FFmpegPath:   resolveCommand(base, *m.Tools.FFmpegPath),
		FFprobePath:  resolveCommand(base, *m.Tools.FFprobePath),
	}
	requireNonEmpty(&p, "tools.exiftool_path", tools.ExifToolPath)
	requireNonEmpty(&p, "tools.ffmpeg_path", tools.FFmpegPath)
	requireNonEmpty(&p, "tools.ffprobe_path", tools.FFprobePath)

	ex := m.Execution
	exec := ExecutionConfig{
		CPU: *ex.CPU, DiskIO: *ex.DiskIO, ImageCodec: *ex.ImageCodec, VideoCodec: *ex.VideoCodec,
		Inference: *ex.Inference, MemoryMiB: *ex.MemoryMiB, MacroWorkers: *ex.MacroWorkers,
		MaxWaiting: *ex.MaxWaiting, FFmpegThreads: *ex.FFmpegThreads,
		FFmpegSoftwarePreset: strings.TrimSpace(*ex.FFmpegSoftwarePreset),
	}
	nonNegative := func(name string, v int) {
		if v < 0 {
			p = append(p, name+" must be non-negative")
		}
	}
	nonNegative("execution.cpu", exec.CPU)
	nonNegative("execution.disk_io", exec.DiskIO)
	nonNegative("execution.image_codec", exec.ImageCodec)
	nonNegative("execution.video_codec", exec.VideoCodec)
	nonNegative("execution.inference", exec.Inference)
	if exec.MemoryMiB < 64 {
		p = append(p, "execution.memory_mib must be at least 64")
	}
	if exec.MacroWorkers < 2 {
		p = append(p, "execution.macro_workers must be at least 2")
	}
	if exec.MaxWaiting < 1 {
		p = append(p, "execution.max_waiting must be positive")
	}
	if exec.FFmpegThreads < 1 {
		p = append(p, "execution.ffmpeg_threads must be positive")
	}
	requireOneOf(&p, "execution.ffmpeg_software_preset", exec.FFmpegSoftwarePreset, presetValues...)
	if exec.CPU == 0 && exec.ImageCodec == 0 && exec.VideoCodec == 0 && exec.Inference == 0 {
		p = append(p, "execution requires at least one of cpu, image_codec, video_codec, inference to be positive")
	}
	if exec.CPU >= 1 && exec.FFmpegThreads > exec.CPU {
		p = append(p, "execution.ffmpeg_threads must not exceed execution.cpu")
	}

	return Config{
		Environment: environment, Database: DatabaseConfig{Path: dbPath}, Server: server, Logging: logging,
		Storage: storage, RepositoryScan: scan, RepositoryTrash: trash, Auth: auth, Transcode: transcode,
		Lumen: lumen, Tools: tools, Execution: exec, Ignored: []string{QueuePathKey},
	}, p
}

// containment is the one INV-05 function: private state sits outside
// storage.path, and the databases outside the backups directory too.
func containment(p *[]string, storage StorageConfig, dbPath, queuePath, logDir, secretKeyFile, tlsStorage string) {
	requireOutsidePath(p, "storage.cloud_state_path", storage.CloudStatePath, storage.Path)
	requireOutsidePath(p, "storage.backups_path", storage.BackupsPath, storage.Path)
	requireOutsidePath(p, "logging.dir", logDir, storage.Path)
	requireOutsidePath(p, "database.path", dbPath, storage.Path)
	requireOutsidePath(p, "database.path", dbPath, storage.BackupsPath)
	requireOutsidePath(p, QueuePathKey, queuePath, storage.Path)
	requireOutsidePath(p, QueuePathKey, queuePath, storage.BackupsPath)
	requireOutsidePath(p, "auth.secret_key_file", secretKeyFile, storage.Path)
	if tlsStorage != "" {
		requireOutsidePath(p, "server.tls.storage_path", tlsStorage, storage.Path)
	}
}

func normalizedRequired(p *[]string, name, value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	requireNonEmpty(p, name, v)
	return v
}
func requireNonEmpty(p *[]string, name, value string) {
	if strings.TrimSpace(value) == "" {
		*p = append(*p, name+" must be non-empty")
	}
}
func requirePositive(p *[]string, name string, value int) {
	if value <= 0 {
		*p = append(*p, name+" must be positive")
	}
}
func requireOneOf(p *[]string, name, value string, allowed ...string) {
	for _, a := range allowed {
		if value == a {
			return
		}
	}
	*p = append(*p, fmt.Sprintf("%s must be one of %s", name, strings.Join(allowed, ", ")))
}

func validateListenAddress(p *[]string, name, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		*p = append(*p, name+" must be non-empty")
		return
	}
	if strings.Contains(value, "://") {
		*p = append(*p, name+" must be host:port, not a URL")
		return
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		*p = append(*p, name+" must be a complete host:port address")
		return
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		*p = append(*p, name+" port must be between 1 and 65535")
	}
	if strings.Contains(host, "%") {
		*p = append(*p, name+" must not contain an IPv6 zone")
	}
}

// NormalizeOrigin parses and serializes one exact browser HTTP(S) origin.
// It performs IDNA lookup canonicalization, lower-cases scheme/hostname, and
// removes default ports. Paths (including a trailing slash), credentials,
// query strings, fragments, and IPv6 zones are rejected.
func NormalizeOrigin(value string) (string, *url.URL, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil {
		return "", nil, errors.New("invalid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", nil, errors.New("scheme must be http or https")
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return "", nil, errors.New("hostname is required")
	}
	if parsed.User != nil {
		return "", nil, errors.New("userinfo is not allowed")
	}
	if parsed.Path != "" || parsed.RawPath != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", nil, errors.New("path, query, and fragment are not allowed")
	}

	rawHost := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if strings.Contains(rawHost, "%") {
		return "", nil, errors.New("IPv6 zones are not allowed")
	}
	var host string
	if ip, ipErr := netip.ParseAddr(rawHost); ipErr == nil {
		host = ip.String()
	} else {
		host, err = idna.Lookup.ToASCII(rawHost)
		if err != nil || !validDomainName(host) {
			return "", nil, errors.New("hostname is not a valid IDNA domain")
		}
		host = strings.ToLower(host)
	}

	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	serializedHost := host
	if port != "" {
		n, portErr := strconv.Atoi(port)
		if portErr != nil || n < 1 || n > 65535 {
			return "", nil, errors.New("port must be between 1 and 65535")
		}
		serializedHost = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		serializedHost = "[" + host + "]"
	}

	normalized := scheme + "://" + serializedHost
	normalizedURL, err := url.Parse(normalized)
	if err != nil {
		return "", nil, errors.New("failed to serialize origin")
	}
	return normalized, normalizedURL, nil
}

func normalizeOriginList(p *[]string, name string, values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for i, value := range values {
		normalized, _, err := NormalizeOrigin(value)
		if err != nil {
			*p = append(*p, fmt.Sprintf("%s[%d] must be an exact http(s) origin: %v", name, i, err))
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	return out
}

func parseTrustedCIDRs(p *[]string, values []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	seen := make(map[netip.Prefix]struct{}, len(values))
	for i, value := range values {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			*p = append(*p, fmt.Sprintf("server.proxy.trusted_cidrs[%d] must be a valid CIDR", i))
			continue
		}
		prefix = prefix.Masked()
		if prefix.Bits() == 0 {
			*p = append(*p, fmt.Sprintf("server.proxy.trusted_cidrs[%d] must not trust an entire address family", i))
			continue
		}
		if _, exists := seen[prefix]; exists {
			continue
		}
		seen[prefix] = struct{}{}
		out = append(out, prefix)
	}
	return out
}

func validateNetworkTopology(p *[]string, server ServerConfig) {
	switch server.TLS.Mode {
	case TLSModeOff:
		requireEmptyTLSFields(p, server.TLS)
	case TLSModeACME:
		if !validACMEHostname(server.TLS.Hostname) {
			*p = append(*p, "server.tls.hostname must be a registrable DNS hostname without a wildcard, port, or trailing dot")
		}
		validateListenAddress(p, "server.tls.http_listen", server.TLS.HTTPListen)
		if listenAddressesConflict(server.Listen, server.TLS.HTTPListen) {
			*p = append(*p, "server.listen and server.tls.http_listen must not conflict")
		}
		if address, err := mail.ParseAddress(server.TLS.Email); err != nil || address.Address != server.TLS.Email {
			*p = append(*p, "server.tls.email must be a valid email address")
		}
		requireNonEmpty(p, "server.tls.storage_path", server.TLS.StoragePath)
	}
}

func requireEmptyTLSFields(p *[]string, tls TLSConfig) {
	if tls.Hostname != "" {
		*p = append(*p, "server.tls.hostname must be empty unless TLS mode is acme")
	}
	if tls.HTTPListen != "" {
		*p = append(*p, "server.tls.http_listen must be empty unless TLS mode is acme")
	}
	if tls.Email != "" {
		*p = append(*p, "server.tls.email must be empty unless TLS mode is acme")
	}
	if tls.StoragePath != "" {
		*p = append(*p, "server.tls.storage_path must be empty unless TLS mode is acme")
	}
}

func normalizeHostname(value string) string {
	value = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
	ascii, err := idna.Lookup.ToASCII(value)
	if err != nil {
		return value
	}
	return strings.ToLower(ascii)
}

func validACMEHostname(host string) bool {
	if host == "" ||
		host == "localhost" ||
		strings.ContainsAny(host, "*:/") ||
		net.ParseIP(host) != nil ||
		!validDomainName(host) {
		return false
	}
	registrable, err := publicsuffix.EffectiveTLDPlusOne(host)
	return err == nil && registrable == host || err == nil && strings.HasSuffix(host, "."+registrable)
}

func listenAddressesConflict(left, right string) bool {
	leftHost, leftPort, leftErr := net.SplitHostPort(left)
	rightHost, rightPort, rightErr := net.SplitHostPort(right)
	if leftErr != nil || rightErr != nil || leftPort != rightPort {
		return false
	}
	if leftHost == rightHost || leftHost == "" || rightHost == "" {
		return true
	}
	leftIP, leftIPErr := netip.ParseAddr(leftHost)
	rightIP, rightIPErr := netip.ParseAddr(rightHost)
	if leftIPErr != nil || rightIPErr != nil {
		return strings.EqualFold(leftHost, rightHost)
	}
	if leftIP == rightIP {
		return true
	}
	return (leftIP.IsUnspecified() && leftIP.Is4() == rightIP.Is4()) ||
		(rightIP.IsUnspecified() && rightIP.Is4() == leftIP.Is4())
}

func requireOutsidePath(p *[]string, name, candidate, root string) {
	if strings.TrimSpace(candidate) == "" || strings.TrimSpace(root) == "" {
		return
	}
	rel, err := filepath.Rel(root, candidate)
	if err != nil || filepath.IsAbs(rel) {
		return
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		*p = append(*p, name+" must be outside storage.path")
	}
}
func requireHTTPURL(p *[]string, name, value string) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		*p = append(*p, name+" must be an absolute http(s) URL")
	}
}
func parsePositiveDuration(p *[]string, name, value string) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || d <= 0 {
		*p = append(*p, name+" must be a positive duration")
		return 0
	}
	return d
}
func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strings.TrimSpace(value))
	}
	return out
}
func validMDNSServiceType(value string) bool {
	parts := strings.Split(value, ".")
	return len(parts) == 2 && strings.HasPrefix(parts[0], "_") && len(parts[0]) > 1 && (parts[1] == "_tcp" || parts[1] == "_udp")
}
func validDomainName(value string) bool {
	value = strings.TrimSuffix(strings.TrimSpace(value), ".")
	if value == "" || len(value) > 253 || strings.ContainsAny(value, "/:") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}
func resolvePath(base, value string) string {
	value = strings.TrimSpace(value)
	// Docker and desktop example manifests use POSIX-rooted paths even when
	// the examples are validated by the Windows Desktop build. filepath.IsAbs
	// only recognizes paths native to the current OS, so also recognize a
	// slash-rooted path before resolving it relative to the manifest.
	if value == "" || filepath.IsAbs(value) || path.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Clean(filepath.Join(base, value))
}
func resolveOptionalPath(base, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return resolvePath(base, value)
}
func resolveCommand(base, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || (!filepath.IsAbs(value) && !strings.ContainsAny(value, `/\\`)) {
		return value
	}
	return resolvePath(base, value)
}
