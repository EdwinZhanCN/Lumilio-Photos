package lumen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"desktop/internal/control/dto"
	"desktop/internal/platform"
)

// DefaultEndpoint is the managed node's Home Native address. It is loopback
// only: the Desktop Server names it as a static node, and the managed node
// does not announce itself on the LAN.
const DefaultEndpoint = "127.0.0.1:50051"

// DefaultControlEndpoint is the managed node's control address: the port after
// [DefaultEndpoint], where the factory looks for it. Desktop states it to
// `lumi apply` instead of relying on Lumi's default.
const DefaultControlEndpoint = "127.0.0.1:50052"

// The choices of Lumi's catalog, shared with the Settings window.
var (
	Capabilities    = dto.LumenCapabilities
	SigLIPModels    = dto.LumenSigLIPModels
	BioCLIPDatasets = dto.LumenBioCLIPDatasets
)

// Runtimes lists the runtimes Lumi supports on a platform, the recommended
// one first when nvidia reports whether an NVIDIA driver is present.
func Runtimes(goos, goarch string, nvidia bool) []string {
	switch {
	case goos == "darwin" && goarch == "arm64":
		return []string{"metal", "cpu"}
	case goos == "windows" && goarch == "amd64":
		if nvidia {
			return []string{"cuda", "cpu", "vulkan"}
		}
		return []string{"cpu", "cuda", "vulkan"}
	case goos == "windows" && goarch == "arm64":
		return []string{"cpu", "vulkan"}
	default:
		return nil
	}
}

// CurrentRuntimes is Runtimes for this computer.
func CurrentRuntimes() []string {
	return Runtimes(runtime.GOOS, runtime.GOARCH, nvidiaDriverPresent())
}

// nvidiaDriverPresent looks for the CUDA driver library that the NVIDIA
// display driver installs, as Lumi does.
func nvidiaDriverPresent() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	_, err := os.Stat(filepath.Join(root, "System32", "nvcuda.dll"))
	return err == nil
}

// DefaultSetup is Lumi's default node: SigLIP 2 Base, Person Recognition, and
// OCR Text Recognition on the recommended runtime.
func DefaultSetup(runtimes []string, cacheDir string) dto.LumenSetup {
	setup := dto.LumenSetup{
		Capabilities:   []string{"siglip", "face", "ocr"},
		SigLIPModel:    SigLIPModels[0],
		BioCLIPDataset: BioCLIPDatasets[0],
		CacheDir:       cacheDir,
	}
	if len(runtimes) > 0 {
		setup.Runtime = runtimes[0]
	}
	return setup
}

// CanonicalSetup validates a setup and puts its capabilities in Lumi's
// order. The runtime is checked against the platform by the caller.
func CanonicalSetup(setup dto.LumenSetup) (dto.LumenSetup, error) {
	result := setup.Clone()
	result.Capabilities = nil
	for _, capability := range Capabilities {
		if setup.Enabled(capability) {
			result.Capabilities = append(result.Capabilities, capability)
		}
	}
	if len(result.Capabilities) == 0 {
		return dto.LumenSetup{}, errors.New("enable at least one Lumi capability")
	}
	if len(result.Capabilities) != len(setup.Capabilities) {
		return dto.LumenSetup{}, fmt.Errorf("unknown or repeated Lumi capability in %v", setup.Capabilities)
	}
	if !slices.Contains(SigLIPModels, setup.SigLIPModel) {
		return dto.LumenSetup{}, fmt.Errorf("unsupported SigLIP model %q", setup.SigLIPModel)
	}
	if !slices.Contains(BioCLIPDatasets, setup.BioCLIPDataset) {
		return dto.LumenSetup{}, fmt.Errorf("unsupported BioCLIP dataset %q", setup.BioCLIPDataset)
	}
	if strings.TrimSpace(setup.Runtime) == "" {
		return dto.LumenSetup{}, errors.New("a Lumi runtime is required")
	}
	cacheDir, err := CanonicalCacheDirectory(setup.CacheDir)
	if err != nil {
		return dto.LumenSetup{}, err
	}
	result.CacheDir = cacheDir
	return result, nil
}

// ApplySetup writes the managed node's configuration with `lumi apply` of
// the installed release, so Lumi alone derives lumid.toml. It never starts
// lumid: the Desktop supervisor does.
func ApplySetup(ctx context.Context, lumiBinary, home, region string, setup dto.LumenSetup) error {
	if strings.TrimSpace(lumiBinary) == "" {
		return errors.New("the lumi binary is required to configure Lumi")
	}
	if !filepath.IsAbs(home) || filepath.Dir(home) == home {
		return errors.New("the Lumi home must be an absolute, non-root directory")
	}
	if err := platform.EnsurePrivateDirectory(home); err != nil {
		return err
	}
	command := newApplyCommand(ctx, lumiBinary, home, region, setup)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(output.String())
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("lumi apply: %s", message)
	}
	return nil
}

// newApplyCommand is `lumi apply` for setup, without a console window on
// Windows.
func newApplyCommand(ctx context.Context, lumiBinary, home, region string, setup dto.LumenSetup) *exec.Cmd {
	command := exec.CommandContext(ctx, lumiBinary, applyArgs(home, region, setup)...)
	configureHiddenProcess(command)
	return command
}

func applyArgs(home, region string, setup dto.LumenSetup) []string {
	var enable, disable []string
	for _, capability := range Capabilities {
		if setup.Enabled(capability) {
			enable = append(enable, capability)
		} else {
			disable = append(disable, capability)
		}
	}
	args := []string{
		"--home", home, "--lang", "en", "apply", "--yes", "--no-start",
		"--runtime", setup.Runtime,
		"--region", setupRegion(region),
		"--cache-dir", setup.CacheDir,
		"--siglip-model", setup.SigLIPModel,
		"--bioclip-dataset", setup.BioCLIPDataset,
		"--discovery", "off",
		"--inference-addr", DefaultEndpoint,
		"--control-addr", DefaultControlEndpoint,
	}
	if len(enable) > 0 {
		args = append(args, "--enable", strings.Join(enable, ","))
	}
	if len(disable) > 0 {
		args = append(args, "--disable", strings.Join(disable, ","))
	}
	return args
}

// ValidateInstalledSetup applies a setup to a disposable home with the
// installed lumi. It proves a reconfiguration before Desktop stops the running
// node or persists the new setup.
func ValidateInstalledSetup(ctx context.Context, root, region string, setup dto.LumenSetup) error {
	current, err := LoadCurrent(root)
	if err != nil {
		return err
	}
	lumi, _, err := current.Binaries(root)
	if err != nil {
		return err
	}
	candidate, err := os.MkdirTemp(root, ".candidate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(candidate)
	return ApplySetup(ctx, lumi, candidate, region, setup)
}

func setupRegion(region string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if region == "cn" || region == "china" {
		return "cn"
	}
	return "other"
}

// CanonicalCacheDirectory validates the untrusted result of the native
// directory picker before it can be persisted or passed to Lumi.
func CanonicalCacheDirectory(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("Lumi cache directory is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(abs)
	if filepath.Dir(clean) == clean {
		return "", errors.New("Lumi cache directory must not be a filesystem root")
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("Lumi cache path is not a directory")
	}
	return filepath.Clean(resolved), nil
}
