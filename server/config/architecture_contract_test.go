package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRuntimeConfigArchitectureHasNoFallbackOrAmbientEnvReaders(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	serverRoot := filepath.Dir(filepath.Dir(thisFile))
	for _, rel := range []string{"config", "app", "internal"} {
		root := filepath.Join(serverRoot, rel)
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			source := string(data)
			if strings.Contains(source, "os.Getenv(") || strings.Contains(source, "os.LookupEnv(") {
				t.Errorf("runtime package reads ambient environment directly: %s", path)
			}
			// Lumen is configured only from the manifest, wherever its client lives.
			for _, forbidden := range []string{"lumenconfig.DefaultConfig(", ".LoadFromEnv("} {
				if strings.Contains(source, forbidden) {
					t.Errorf("Lumen ambient/default config was reintroduced in %s: %s", path, forbidden)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	configSource, err := os.ReadFile(filepath.Join(serverRoot, "config", "config.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"LoadOptions", "ProcessEnv", "defaultAppConfigForEnvironment", "applyEnvOverrides"} {
		if strings.Contains(string(configSource), forbidden) {
			t.Errorf("config fallback API was reintroduced: %s", forbidden)
		}
	}
}
