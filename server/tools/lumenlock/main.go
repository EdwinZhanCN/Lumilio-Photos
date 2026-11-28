// Command lumenlock owns the Lumi release pin in lumen.lock.json and the files
// derived from it: the Desktop's generated archive catalog and the Lumi image
// that the Docker deployment runs.
//
//   - check  validates only committed local state. It is deterministic and safe
//     for every CI run.
//   - verify proves the pin against the remote release without writing.
//   - sync   performs the same remote proof, then atomically reconciles derived
//     lock fields and generated files.
//
// Renovate owns only lock.release. All other lock fields, the catalog, and the
// image references in deploy/compose are derived by sync.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	controlv2 "github.com/edwinzhancn/lumen-sdk/proto/lumi/control/v2"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	lockFileName     = "lumen.lock.json"
	catalogPath      = "desktop/internal/lumen/release_catalog.go"
	controlProtoPath = "proto/lumi/control/v2/control.proto"
	imageRepository  = "ghcr.io/edwinzhancn/lumi"
	userAgent        = "Lumilio-Photos-lumenlock"
	checksumsName    = "SHA256SUMS"
	lockSchema       = 3
)

// desktopPlatforms maps each GOOS/GOARCH that Desktop ships for to the Lumi
// release archive that serves it.
var desktopPlatforms = []struct{ platform, archive string }{
	{"darwin/arm64", "lumi-aarch64-apple-darwin.tar.gz"},
	{"windows/amd64", "lumi-x86_64-pc-windows-msvc.zip"},
	{"windows/arm64", "lumi-aarch64-pc-windows-msvc.zip"},
}

// composeFiles pin the Lumi image of the Docker deployment.
var composeFiles = []string{
	"deploy/compose/compose.yml",
	"deploy/compose/lumi.compose.yml",
}

var (
	releaseRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
	repoRe    = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(\.git)?$`)
	sha256Re  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	sha40Re   = regexp.MustCompile(`^[a-f0-9]{40}$`)
	imageRe   = regexp.MustCompile(`^` + regexp.QuoteMeta(imageRepository) + `:([0-9A-Za-z.-]+)@sha256:[a-f0-9]{64}$`)
	// composeImageRe finds the Lumi image line of a compose file.
	composeImageRe = regexp.MustCompile(`(?m)^(\s*image:\s*)` + regexp.QuoteMeta(imageRepository) + `:\S+\s*$`)
)

type lock struct {
	SchemaVersion      int    `json:"schemaVersion"`
	Repository         string `json:"repository"`
	Release            string `json:"release"`
	Revision           string `json:"revision"`
	ChecksumsSHA256    string `json:"checksumsSha256"`
	Image              string `json:"image"`
	CatalogSHA256      string `json:"catalogSha256"`
	ControlProtoSHA256 string `json:"controlProtoSha256"`
}

type remoteState struct {
	revision      string
	checksumsHash string
	image         string
	catalog       []byte
	protoHash     string
}

func main() {
	if len(os.Args) < 3 || (os.Args[1] != "sync" && os.Args[1] != "verify" && os.Args[1] != "check") {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/lumenlock <check|verify|sync> <repository-root> [--release vX.Y.Z]")
		os.Exit(2)
	}
	root, err := filepath.Abs(os.Args[2])
	if err != nil {
		fail(err)
	}
	target, err := parseReleaseArg(os.Args[3:])
	if err != nil {
		fail(err)
	}
	if target != "" && os.Args[1] != "sync" {
		fail(errors.New("--release is only valid with sync"))
	}
	if err := run(os.Args[1], root, target); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "lumenlock:", err)
	os.Exit(1)
}

func run(mode, root, targetRelease string) error {
	lockPath := filepath.Join(root, lockFileName)
	current, err := readLock(lockPath)
	if err != nil {
		return err
	}
	if mode == "check" {
		return checkLocal(root, current)
	}
	if targetRelease != "" {
		current.Release = targetRelease
	}

	remote, err := inspectRemote(current)
	if err != nil {
		return err
	}
	if mode == "verify" {
		if err := compareRemote(root, current, remote); err != nil {
			return err
		}
		fmt.Printf("lumen:verify ok — %s release, checksums, revision, control proto, image, and Desktop archives verified\n", current.Release)
		return nil
	}

	changed := false
	catalogAbs := filepath.Join(root, filepath.FromSlash(catalogPath))
	if existing, _ := os.ReadFile(catalogAbs); !bytesEqual(existing, remote.catalog) {
		if err := writeAtomic(catalogAbs, remote.catalog, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", catalogPath, err)
		}
		changed = true
		fmt.Printf("lumen:sync regenerated %s from %s\n", catalogPath, current.Release)
	}
	for _, name := range composeFiles {
		path := filepath.Join(root, filepath.FromSlash(name))
		existing, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		updated, err := pinComposeImage(existing, remote.image)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if !bytesEqual(existing, updated) {
			if err := writeAtomic(path, updated, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", name, err)
			}
			changed = true
			fmt.Printf("lumen:sync pinned %s to %s\n", name, remote.image)
		}
	}

	current.Revision = remote.revision
	current.ChecksumsSHA256 = remote.checksumsHash
	current.Image = remote.image
	current.CatalogSHA256 = sha256Hex(remote.catalog)
	current.ControlProtoSHA256 = remote.protoHash
	encoded, err := encodeLock(current)
	if err != nil {
		return err
	}
	if existing, _ := os.ReadFile(lockPath); !bytesEqual(existing, encoded) {
		if err := writeAtomic(lockPath, encoded, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", lockFileName, err)
		}
		changed = true
		fmt.Printf("lumen:sync reconciled %s (revision %s)\n", lockFileName, current.Revision[:12])
	}
	if !changed {
		fmt.Printf("lumen:sync ok — %s, %s, and the compose images are already in sync\n", lockFileName, catalogPath)
	}
	return checkLocal(root, current)
}

func parseReleaseArg(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if len(args) != 2 || args[0] != "--release" {
		return "", errors.New("expected --release vX.Y.Z")
	}
	if !releaseRe.MatchString(args[1]) {
		return "", fmt.Errorf("--release must be a semver tag like v0.1.2")
	}
	return args[1], nil
}

func readLock(path string) (lock, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return lock{}, fmt.Errorf("read %s: %w", path, err)
	}
	return parseLock(raw)
}

func parseLock(raw []byte) (lock, error) {
	var parsed lock
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return parsed, fmt.Errorf("decode %s: %w", lockFileName, err)
	}
	if parsed.SchemaVersion != lockSchema {
		return parsed, fmt.Errorf("%s must use schemaVersion %d", lockFileName, lockSchema)
	}
	if !repoRe.MatchString(parsed.Repository) {
		return parsed, fmt.Errorf("%s repository must be an HTTPS GitHub URL", lockFileName)
	}
	if !releaseRe.MatchString(parsed.Release) {
		return parsed, fmt.Errorf("%s release must be a semver tag like v0.1.2", lockFileName)
	}
	if !sha40Re.MatchString(parsed.Revision) {
		return parsed, fmt.Errorf("%s revision must be a full 40-character commit SHA", lockFileName)
	}
	if !imageRe.MatchString(parsed.Image) {
		return parsed, fmt.Errorf("%s image must be %s:<version>@sha256:<digest>", lockFileName, imageRepository)
	}
	for name, value := range map[string]string{
		"checksumsSha256":    parsed.ChecksumsSHA256,
		"catalogSha256":      parsed.CatalogSHA256,
		"controlProtoSha256": parsed.ControlProtoSHA256,
	} {
		if !sha256Re.MatchString(value) {
			return parsed, fmt.Errorf("%s %s must be a lowercase SHA-256", lockFileName, name)
		}
	}
	return parsed, nil
}

func checkLocal(root string, current lock) error {
	catalog, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(catalogPath)))
	if err != nil {
		return fmt.Errorf("read %s: %w", catalogPath, err)
	}
	if got := sha256Hex(catalog); got != current.CatalogSHA256 {
		return fmt.Errorf("%s hash is %s, lock expects %s; run `task lumen:sync`", catalogPath, got, current.CatalogSHA256)
	}
	if !strings.Contains(string(catalog), fmt.Sprintf("const OfficialReleaseVersion = %q", current.Release)) {
		return fmt.Errorf("%s does not declare lock release %s", catalogPath, current.Release)
	}
	if tag := imageRe.FindStringSubmatch(current.Image)[1]; tag != strings.TrimPrefix(current.Release, "v") {
		return fmt.Errorf("%s image tag %s is not release %s; run `task lumen:sync`", lockFileName, tag, current.Release)
	}
	for _, name := range composeFiles {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		found := composeImageRe.FindAll(raw, -1)
		if len(found) != 1 || strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(found[0])), "image:")) != current.Image {
			return fmt.Errorf("%s must run exactly the locked image %s; run `task lumen:sync`", name, current.Image)
		}
	}
	fmt.Printf("lumen:check ok — lock, catalog, and compose images agree on Lumi %s\n", current.Release)
	return nil
}

func inspectRemote(current lock) (remoteState, error) {
	baseURL := strings.TrimSuffix(current.Repository, ".git")
	checksumsRaw, err := fetch(fmt.Sprintf("%s/releases/download/%s/%s", baseURL, current.Release, checksumsName))
	if err != nil {
		return remoteState{}, err
	}
	checks, err := parseChecksums(checksumsRaw)
	if err != nil {
		return remoteState{}, err
	}
	archives := make(map[string]string, len(desktopPlatforms))
	for _, item := range desktopPlatforms {
		digest := checks[item.archive]
		if digest == "" {
			return remoteState{}, fmt.Errorf("%s of %s lacks %s for Desktop %s", checksumsName, current.Release, item.archive, item.platform)
		}
		archives[item.platform] = digest
	}

	revision, err := resolveTagCommit(current.Repository, current.Release)
	if err != nil {
		return remoteState{}, err
	}
	protoURL, err := rawURL(current.Repository, revision, controlProtoPath)
	if err != nil {
		return remoteState{}, err
	}
	proto, err := fetch(protoURL)
	if err != nil {
		return remoteState{}, err
	}
	if err := matchControlProto(proto); err != nil {
		return remoteState{}, fmt.Errorf("Lumi %s %s: %w", current.Release, controlProtoPath, err)
	}

	tag := strings.TrimPrefix(current.Release, "v")
	digest, err := imageDigest(tag)
	if err != nil {
		return remoteState{}, fmt.Errorf("resolve %s:%s: %w", imageRepository, tag, err)
	}
	return remoteState{
		revision:      revision,
		checksumsHash: sha256Hex(checksumsRaw),
		image:         imageRepository + ":" + tag + "@" + digest,
		catalog:       []byte(generateCatalog(current.Release, archives)),
		protoHash:     sha256Hex(proto),
	}, nil
}

func compareRemote(root string, current lock, remote remoteState) error {
	if current.Revision != remote.revision || current.ChecksumsSHA256 != remote.checksumsHash {
		return fmt.Errorf("%s remote provenance is stale; run `task lumen:sync`", lockFileName)
	}
	if current.Image != remote.image {
		return fmt.Errorf("%s image %s is not the published %s; run `task lumen:sync`", lockFileName, current.Image, remote.image)
	}
	if current.ControlProtoSHA256 != remote.protoHash {
		return fmt.Errorf("%s control proto hash is stale; run `task lumen:sync`", lockFileName)
	}
	catalog, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(catalogPath)))
	if err != nil {
		return err
	}
	if !bytesEqual(catalog, remote.catalog) || current.CatalogSHA256 != sha256Hex(remote.catalog) {
		return fmt.Errorf("%s is stale for %s; run `task lumen:sync`", catalogPath, current.Release)
	}
	return checkLocal(root, current)
}

// parseChecksums reads a sha256sum listing: "<digest>  <file>" per line.
func parseChecksums(raw []byte) (map[string]string, error) {
	checks := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || !sha256Re.MatchString(fields[0]) {
			return nil, fmt.Errorf("malformed %s line %q", checksumsName, line)
		}
		name := strings.TrimPrefix(fields[1], "*")
		if _, duplicate := checks[name]; duplicate {
			return nil, fmt.Errorf("%s repeats %s", checksumsName, name)
		}
		checks[name] = fields[0]
	}
	return checks, scanner.Err()
}

func resolveTagCommit(repository, release string) (string, error) {
	output, err := exec.Command("git", "ls-remote", repository, "refs/tags/"+release, "refs/tags/"+release+"^{}").Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s %s: %w", repository, release, err)
	}
	refs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			refs[fields[1]] = fields[0]
		}
	}
	commit := refs["refs/tags/"+release+"^{}"]
	if commit == "" {
		commit = refs["refs/tags/"+release]
	}
	if !sha40Re.MatchString(commit) {
		return "", fmt.Errorf("tag %s not found in %s", release, repository)
	}
	return commit, nil
}

func rawURL(repository, revision, path string) (string, error) {
	match := repoRe.FindStringSubmatch(repository)
	if match == nil {
		return "", fmt.Errorf("unsupported repository %s", repository)
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", match[1], match[2], revision, path), nil
}

// imageDigest resolves a tag of the public Lumi image to its manifest digest
// through the registry API with an anonymous pull token.
func imageDigest(tag string) (string, error) {
	repository := strings.TrimPrefix(imageRepository, "ghcr.io/")
	tokenRaw, err := fetch("https://ghcr.io/token?scope=repository:" + repository + ":pull")
	if err != nil {
		return "", err
	}
	var token struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokenRaw, &token); err != nil || token.Token == "" {
		return "", errors.New("ghcr.io returned no pull token")
	}
	request, err := http.NewRequest(http.MethodHead, "https://ghcr.io/v2/"+repository+"/manifests/"+tag, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+token.Token)
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", strings.Join([]string{
		"application/vnd.oci.image.index.v1+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.v2+json",
	}, ", "))
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s", response.Status)
	}
	digest := response.Header.Get("Docker-Content-Digest")
	if !regexp.MustCompile(`^sha256:[a-f0-9]{64}$`).MatchString(digest) {
		return "", fmt.Errorf("registry returned digest %q", digest)
	}
	return digest, nil
}

func pinComposeImage(raw []byte, image string) ([]byte, error) {
	if found := composeImageRe.FindAll(raw, -1); len(found) != 1 {
		return nil, fmt.Errorf("expected one %s image line, found %d", imageRepository, len(found))
	}
	return composeImageRe.ReplaceAll(raw, []byte("${1}"+image)), nil
}

func generateCatalog(release string, archives map[string]string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "// Code generated by `task lumen:sync` from the Lumi release checksums.\n")
	fmt.Fprintf(&builder, "// Source: release %s. DO NOT EDIT.\n\npackage lumen\n\n", release)
	fmt.Fprintf(&builder, "// OfficialReleaseVersion is pinned into the Desktop binary.\n")
	fmt.Fprintf(&builder, "const OfficialReleaseVersion = %q\n\n", release)
	fmt.Fprintf(&builder, "// officialReleaseArtifacts is the Lumi archive for each GOOS/GOARCH.\n")
	fmt.Fprintf(&builder, "var officialReleaseArtifacts = map[string]ReleaseArtifact{\n")
	platforms := make([]string, 0, len(desktopPlatforms))
	files := map[string]string{}
	for _, item := range desktopPlatforms {
		platforms = append(platforms, item.platform)
		files[item.platform] = item.archive
	}
	sort.Strings(platforms)
	for _, platform := range platforms {
		fmt.Fprintf(&builder, "\t%q: {\n", platform)
		fmt.Fprintf(&builder, "\t\tVersion: OfficialReleaseVersion, Platform: %q,\n", platform)
		fmt.Fprintf(&builder, "\t\tFileName: %q,\n", files[platform])
		fmt.Fprintf(&builder, "\t\tURL:      officialReleasePrefix + OfficialReleaseVersion + %q,\n", "/"+files[platform])
		fmt.Fprintf(&builder, "\t\tSHA256:   %q,\n", archives[platform])
		fmt.Fprintf(&builder, "\t},\n")
	}
	builder.WriteString("}\n")
	return builder.String()
}

// matchControlProto proves that a control.proto declares the same services,
// messages, and enums as the SDK's generated controlv2 package that Desktop
// compiles against: names, field numbers, types, and labels.
func matchControlProto(source []byte) error {
	want := descriptorShape(controlv2.File_lumi_control_v2_control_proto)
	got, err := protoShape(string(source))
	if err != nil {
		return err
	}
	var missing, extra []string
	for line := range want {
		if !got[line] {
			missing = append(missing, line)
		}
	}
	for line := range got {
		if !want[line] {
			extra = append(extra, line)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return nil
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return fmt.Errorf("differs from the SDK's controlv2: Lumi lacks %v and adds %v; update the Lumen SDK first", missing, extra)
}

func descriptorShape(file protoreflect.FileDescriptor) map[string]bool {
	shape := map[string]bool{}
	for i := 0; i < file.Services().Len(); i++ {
		service := file.Services().Get(i)
		for j := 0; j < service.Methods().Len(); j++ {
			method := service.Methods().Get(j)
			output := string(method.Output().FullName())
			if method.IsStreamingServer() {
				output = "stream " + output
			}
			shape[fmt.Sprintf("rpc %s.%s(%s) %s", service.Name(), method.Name(), method.Input().FullName(), output)] = true
		}
	}
	for i := 0; i < file.Enums().Len(); i++ {
		enum := file.Enums().Get(i)
		for j := 0; j < enum.Values().Len(); j++ {
			value := enum.Values().Get(j)
			shape[fmt.Sprintf("enum %s.%s = %d", enum.Name(), value.Name(), value.Number())] = true
		}
	}
	for i := 0; i < file.Messages().Len(); i++ {
		message := file.Messages().Get(i)
		shape["message "+string(message.Name())] = true
		for j := 0; j < message.Fields().Len(); j++ {
			field := message.Fields().Get(j)
			kind := field.Kind().String()
			switch {
			case field.Message() != nil:
				kind = string(field.Message().FullName())
			case field.Enum() != nil:
				kind = string(field.Enum().FullName())
			}
			label := ""
			if field.Cardinality() == protoreflect.Repeated {
				label = "repeated "
			} else if field.HasOptionalKeyword() {
				label = "optional "
			}
			shape[fmt.Sprintf("field %s.%s: %s%s = %d", message.Name(), field.Name(), label, kind, field.Number())] = true
		}
	}
	return shape
}

var (
	protoPackageRe = regexp.MustCompile(`^package\s+([\w.]+)\s*;$`)
	protoBlockRe   = regexp.MustCompile(`^(service|message|enum)\s+(\w+)\s*\{(\s*\})?$`)
	protoRPCRe     = regexp.MustCompile(`^rpc\s+(\w+)\s*\(\s*([\w.]+)\s*\)\s*returns\s*\(\s*(stream\s+)?([\w.]+)\s*\)\s*;$`)
	protoFieldRe   = regexp.MustCompile(`^(repeated\s+|optional\s+)?([\w.]+)\s+(\w+)\s*=\s*(\d+)\s*;$`)
	protoValueRe   = regexp.MustCompile(`^(\w+)\s*=\s*(\d+)\s*;$`)
)

// protoShape reads the flat proto3 subset that the control API uses (no
// nesting, oneofs, maps, or options inside blocks) into descriptorShape's form.
func protoShape(source string) (map[string]bool, error) {
	shape := map[string]bool{}
	pkg, kind, name := "", "", ""
	type pendingField struct{ message, label, typ, field, number string }
	var fields []pendingField
	for number, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		if index := strings.Index(line, "//"); index >= 0 {
			line = strings.TrimSpace(line[:index])
		}
		switch {
		case line == "":
		case kind == "" && strings.HasPrefix(line, "syntax"), kind == "" && strings.HasPrefix(line, "import"), kind == "" && strings.HasPrefix(line, "option"):
		case kind == "" && protoPackageRe.MatchString(line):
			pkg = protoPackageRe.FindStringSubmatch(line)[1]
		case kind == "" && protoBlockRe.MatchString(line):
			match := protoBlockRe.FindStringSubmatch(line)
			kind, name = match[1], match[2]
			if kind == "message" {
				shape["message "+name] = true
			}
			if match[3] != "" {
				kind, name = "", ""
			}
		case kind != "" && line == "}":
			kind, name = "", ""
		case kind == "service" && protoRPCRe.MatchString(line):
			match := protoRPCRe.FindStringSubmatch(line)
			output := qualify(pkg, match[4])
			if match[3] != "" {
				output = "stream " + output
			}
			shape[fmt.Sprintf("rpc %s.%s(%s) %s", name, match[1], qualify(pkg, match[2]), output)] = true
		case kind == "enum" && protoValueRe.MatchString(line):
			match := protoValueRe.FindStringSubmatch(line)
			shape[fmt.Sprintf("enum %s.%s = %s", name, match[1], match[2])] = true
		case kind == "message" && protoFieldRe.MatchString(line):
			match := protoFieldRe.FindStringSubmatch(line)
			fields = append(fields, pendingField{name, strings.TrimSpace(match[1]), match[2], match[3], match[4]})
		default:
			return nil, fmt.Errorf("line %d is outside the supported proto subset: %q", number+1, line)
		}
	}
	if kind != "" {
		return nil, fmt.Errorf("%s %s is not closed", kind, name)
	}
	for _, field := range fields {
		typ := field.typ
		if !scalarKinds[typ] {
			typ = qualify(pkg, typ)
		}
		label := ""
		if field.label != "" {
			label = field.label + " "
		}
		shape[fmt.Sprintf("field %s.%s: %s%s = %s", field.message, field.field, label, typ, field.number)] = true
	}
	return shape, nil
}

var scalarKinds = map[string]bool{
	"double": true, "float": true, "int32": true, "int64": true, "uint32": true, "uint64": true,
	"sint32": true, "sint64": true, "fixed32": true, "fixed64": true, "sfixed32": true,
	"sfixed64": true, "bool": true, "string": true, "bytes": true,
}

func qualify(pkg, name string) string {
	if strings.Contains(name, ".") {
		return name
	}
	return pkg + "." + name
}

func encodeLock(value lock) ([]byte, error) {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func fetch(url string) ([]byte, error) {
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := (&http.Client{Timeout: 60 * time.Second}).Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %s", url, response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, 16<<20))
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func bytesEqual(left, right []byte) bool {
	return string(left) == string(right)
}
