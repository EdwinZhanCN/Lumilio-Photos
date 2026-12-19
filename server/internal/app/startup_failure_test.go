package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
)

func TestStartupFailureClassification(t *testing.T) {
	cases := []struct {
		err  error
		code StartupFailureCode
	}{
		{catalog.ErrForeignCatalog, StartupFailureCatalogLineageUnsupported},
		{catalog.ErrCatalogNewer, StartupFailureCatalogNewer},
		{config.ErrManifestIncompatible, StartupFailureConfigurationIncompatible},
		{config.ErrManifestUpgradeRequired, StartupFailureConfigurationUpgradeRequired},
		{ErrDefaultStorageMigrationRejected, StartupFailureDefaultStorageMigrationRejected},
		{ErrDefaultStorageUnavailable, StartupFailureDefaultStorageUnavailable},
		{errors.New("anything else"), StartupFailureUnclassified},
	}
	for _, c := range cases {
		wrapped := fmt.Errorf("open: %w", c.err)
		got := ClassifyStartupFailure(wrapped)
		if got.Code != c.code || !errors.Is(got, c.err) {
			t.Errorf("%v classified %q, want %q", c.err, got.Code, c.code)
		}
		if len(got.Guidance()) == 0 {
			t.Errorf("%q has no guidance", got.Code)
		}
		// Classifying a classified failure keeps it.
		if again := ClassifyStartupFailure(got); again != got {
			t.Errorf("%q was reclassified", got.Code)
		}
		out := DescribeStartupFailure(wrapped)
		if !strings.Contains(out, "startup failure: "+string(c.code)) || !strings.HasPrefix(out, "server exited with error: ") {
			t.Errorf("description of %q = %q", c.code, out)
		}
	}
	if ClassifyStartupFailure(nil) != nil || DescribeStartupFailure(nil) != "" {
		t.Error("nil classifies to nil and describes as empty")
	}
}

func TestGuidanceNeverSuggestsDeletingMedia(t *testing.T) {
	for _, code := range []StartupFailureCode{StartupFailureCatalogLineageUnsupported, StartupFailureCatalogNewer,
		StartupFailureConfigurationIncompatible, StartupFailureConfigurationUpgradeRequired,
		StartupFailureDefaultStorageMigrationRejected, StartupFailureDefaultStorageUnavailable, StartupFailureUnclassified} {
		for _, line := range (&StartupFailure{Code: code}).Guidance() {
			if strings.Contains(strings.ToLower(line), "delete") {
				t.Errorf("%s: %q", code, line)
			}
		}
	}
}
