package httpapi

import (
	"encoding/json"
	"fmt"
	"testing"
)

// The contract version is the document's info.version, and the range the
// identity probe reports is a range.
func TestContractVersions(t *testing.T) {
	var doc struct{ Info struct{ Version string } }
	if err := json.Unmarshal(ContractDocument(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Info.Version != ContractVersion {
		t.Errorf("info.version is %q, ContractVersion %q", doc.Info.Version, ContractVersion)
	}
	parse := func(v string) (major, minor int) {
		if _, err := fmt.Sscanf(v, "%d.%d", &major, &minor); err != nil || fmt.Sprintf("%d.%d", major, minor) != v {
			t.Errorf("%q is not major.minor", v)
		}
		return major, minor
	}
	major, minor := parse(ContractVersion)
	oldMajor, oldMinor := parse(OldestCompatibleContractVersion)
	if oldMajor > major || oldMajor == major && oldMinor > minor {
		t.Errorf("the oldest compatible version %s is newer than %s", OldestCompatibleContractVersion, ContractVersion)
	}
}
