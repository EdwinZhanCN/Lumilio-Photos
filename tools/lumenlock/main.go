// Command lumenlock owns the Lumi release pin in lumen.lock.json and the Lumi
// image the Docker deployment runs.
//
//   - check  validates only committed local state: the lock is well formed
//     and every compose file runs exactly the locked image. It is
//     deterministic and safe for every CI run.
//   - verify proves the pin against the remote release without writing: the
//     tag's commit and the image digest the registry publishes for it.
//   - sync   performs the same remote proof, then atomically rewrites the lock
//     and the compose image lines.
//
// Renovate owns only lock.release; revision and image are derived by sync.
//
//	go run ./lumenlock <check|verify|sync> <repository-root> [--release vX.Y.Z]
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	lockFileName    = "lumen.lock.json"
	imageRepository = "ghcr.io/edwinzhancn/lumi"
	userAgent       = "Lumilio-Photos-lumenlock"
	lockSchema      = 4
)

// composeFiles pin the Lumi image of the Docker deployment.
var composeFiles = []string{
	"deploy/compose/compose.yml",
	"deploy/compose/lumi.compose.yml",
}

var (
	releaseRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)
	repoRe    = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(\.git)?$`)
	sha40Re   = regexp.MustCompile(`^[a-f0-9]{40}$`)
	digestRe  = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	imageRe   = regexp.MustCompile(`^` + regexp.QuoteMeta(imageRepository) + `:([0-9A-Za-z.-]+)@sha256:[a-f0-9]{64}$`)
	// composeImageRe finds the Lumi image line of a compose file.
	composeImageRe = regexp.MustCompile(`(?m)^(\s*image:\s*)` + regexp.QuoteMeta(imageRepository) + `:\S+\s*$`)
)

type lock struct {
	SchemaVersion int    `json:"schemaVersion"`
	Repository    string `json:"repository"`
	Release       string `json:"release"`
	Revision      string `json:"revision"`
	Image         string `json:"image"`
}

type remoteState struct {
	revision string
	image    string
}

func main() {
	if len(os.Args) < 3 || (os.Args[1] != "sync" && os.Args[1] != "verify" && os.Args[1] != "check") {
		fmt.Fprintln(os.Stderr, "usage: lumenlock <check|verify|sync> <repository-root> [--release vX.Y.Z]")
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
		if current.Revision != remote.revision {
			return fmt.Errorf("%s revision is not the commit of %s; run `task lumen:sync`", lockFileName, current.Release)
		}
		if current.Image != remote.image {
			return fmt.Errorf("%s image %s is not the published %s; run `task lumen:sync`", lockFileName, current.Image, remote.image)
		}
		if err := checkLocal(root, current); err != nil {
			return err
		}
		fmt.Printf("lumen:verify ok — %s revision and image verified against the release\n", current.Release)
		return nil
	}

	changed := false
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
		if string(existing) != string(updated) {
			if err := writeAtomic(path, updated, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", name, err)
			}
			changed = true
			fmt.Printf("lumen:sync pinned %s to %s\n", name, remote.image)
		}
	}

	current.Revision = remote.revision
	current.Image = remote.image
	encoded, err := encodeLock(current)
	if err != nil {
		return err
	}
	if existing, _ := os.ReadFile(lockPath); string(existing) != string(encoded) {
		if err := writeAtomic(lockPath, encoded, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", lockFileName, err)
		}
		changed = true
		fmt.Printf("lumen:sync reconciled %s (revision %s)\n", lockFileName, current.Revision[:12])
	}
	if !changed {
		fmt.Printf("lumen:sync ok — %s and the compose images are already in sync\n", lockFileName)
	}
	return checkLocal(root, current)
}

func parseReleaseArg(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if len(args) != 2 || args[0] != "--release" || !releaseRe.MatchString(args[1]) {
		return "", errors.New("expected --release vX.Y.Z")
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
	return parsed, nil
}

func checkLocal(root string, current lock) error {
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
	fmt.Printf("lumen:check ok — lock and compose images agree on Lumi %s\n", current.Release)
	return nil
}

func inspectRemote(current lock) (remoteState, error) {
	revision, err := resolveTagCommit(current.Repository, current.Release)
	if err != nil {
		return remoteState{}, err
	}
	tag := strings.TrimPrefix(current.Release, "v")
	digest, err := imageDigest(tag)
	if err != nil {
		return remoteState{}, fmt.Errorf("resolve %s:%s: %w", imageRepository, tag, err)
	}
	return remoteState{revision: revision, image: imageRepository + ":" + tag + "@" + digest}, nil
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
	if !digestRe.MatchString(digest) {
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
