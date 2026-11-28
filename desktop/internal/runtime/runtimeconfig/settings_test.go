package runtimeconfig

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"desktop/internal/control/dto"
	"desktop/internal/platform/stateversion"
)

func lumenSetup(cacheDir string) dto.LumenSetup {
	return dto.LumenSetup{
		Capabilities: []string{"siglip", "face"}, SigLIPModel: "siglip2-base-patch16-224",
		BioCLIPDataset: "TreeOfLife200MCore", Runtime: "metal", CacheDir: cacheDir,
	}
}

func TestSettingsWithoutLumenSetupLoadAndPersistOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.v1.json")
	legacy := `{"schemaVersion":1,"locale":"en","region":"global","updateChannel":"stable","theme":"system","runtimeDesiredState":"stopped","lumenDesiredState":"disabled"}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings.LumenSetup != nil {
		t.Fatalf("settings without a Lumen setup loaded %+v", settings.LumenSetup)
	}
	setup := lumenSetup(filepath.Join(t.TempDir(), "lumen-cache"))
	settings.LumenSetup = &setup
	if err := SaveSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LumenSetup == nil || !loaded.LumenSetup.Equal(setup) {
		t.Fatalf("persisted setup = %+v, want %+v", loaded.LumenSetup, setup)
	}
}

func TestSettingsRejectsMalformedLumenSetup(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "models")
	for name, change := range map[string]func(*dto.LumenSetup){
		"relative cache": func(s *dto.LumenSetup) { s.CacheDir = "relative/cache" },
		"root cache":     func(s *dto.LumenSetup) { s.CacheDir = string(filepath.Separator) },
		"no cache":       func(s *dto.LumenSetup) { s.CacheDir = "" },
		"no capability":  func(s *dto.LumenSetup) { s.Capabilities = nil },
		"spaced runtime": func(s *dto.LumenSetup) { s.Runtime = "metal gpu" },
		"slashed model":  func(s *dto.LumenSetup) { s.SigLIPModel = "../model" },
		"empty dataset":  func(s *dto.LumenSetup) { s.BioCLIPDataset = "" },
	} {
		settings := DefaultSettings()
		setup := lumenSetup(cacheDir)
		change(&setup)
		settings.LumenSetup = &setup
		if err := SaveSettings(filepath.Join(t.TempDir(), "settings.v1.json"), settings); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
}

func TestLumenSetupStorePersistsTheWholeSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.v1.json")
	if err := SaveSettings(path, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	setup := lumenSetup(filepath.Join(t.TempDir(), "models"))
	if err := NewLumenSetupStore(path).SaveSetup(context.Background(), setup); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LumenSetup == nil || !loaded.LumenSetup.Equal(setup) {
		t.Fatalf("persisted setup = %+v", loaded.LumenSetup)
	}
}

// TestLoadSettingsRejectsNewerSchemaVersion proves user settings from a newer
// Desktop are refused with a named cause rather than misread or reset.
func TestLoadSettingsRejectsNewerSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion": 2, "locale": "en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSettings(path)
	if !errors.Is(err, stateversion.ErrNewer) {
		t.Fatalf("newer settings error = %v, want stateversion.ErrNewer", err)
	}
}
