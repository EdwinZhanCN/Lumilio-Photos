package ops_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// The descriptor is the one the old server served, field by field (recording
// cloud-credentials-refusals, step "providers").
func TestICloudDescriptor(t *testing.T) {
	d := ops.ICloud{}.Descriptor()
	if d.ID != ops.KindICloud || d.Title != "cloudProvider.icloud.title" || d.Description != "cloudProvider.icloud.description" ||
		d.Status != "enabled" || d.SecurityNote != "cloudProvider.icloud.securityNote" {
		t.Fatalf("descriptor = %+v", d)
	}
	var names []string
	for _, f := range d.FormFields {
		names = append(names, f.Name+":"+f.Type)
		if !f.Required {
			t.Errorf("%s is not required", f.Name)
		}
	}
	if want := []string{"username:email", "password:password", "domain:select"}; !equal(names, want) {
		t.Errorf("form = %v", names)
	}
	if d.FormFields[0].Placeholder != "you@icloud.com" || d.FormFields[0].Autocomplete != "username" || d.FormFields[1].Autocomplete != "current-password" {
		t.Errorf("fields = %+v", d.FormFields)
	}
	if o := d.FormFields[2].Options; len(o) != 2 || o[0] != (ops.Option{Value: "com", Label: "cloudProvider.icloud.option.domain.com"}) || o[1].Value != "cn" {
		t.Errorf("domain options = %+v", o)
	}
	if c := d.ChallengeFields; len(c) != 1 || c[0].Name != "code" || c[0].Autocomplete != "one-time-code" || c[0].Placeholder != "123456" || !c[0].Required {
		t.Errorf("challenge = %+v", c)
	}
	if _, err := json.Marshal(d); err != nil {
		t.Error(err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// An account needs a username and a password; it is identified by the
// lower-cased username, masked to its first and last character, and a domain
// other than cn is com.
func TestICloudIdentity(t *testing.T) {
	p := ops.ICloud{}
	for _, in := range []map[string]string{
		{}, {"domain": "com"}, {"username": "someone@example.com", "domain": "com"}, {"password": "secret", "domain": "com"},
		{"username": "  ", "password": "x"}, {"username": "u", "password": "  "},
	} {
		if _, err := p.Identity(in); err == nil || err.Error() != "username and password are required" {
			t.Errorf("Identity(%v) err = %v", in, err)
		}
	}
	cases := []struct{ user, domain, masked, dom string }{
		{"someone@example.com", "", "s*****e@example.com", "com"},
		{" Ab@x.org ", "CN", "A*@x.org", "cn"},
		{"a", "us", "*", "com"},
		{"abc", "cn", "a*c", "cn"},
	}
	for _, c := range cases {
		got, err := p.Identity(map[string]string{"username": c.user, "password": "pw", "domain": c.domain})
		if err != nil || got.Masked != c.masked || got.DefaultName != c.masked || got.Public["domain"] != c.dom {
			t.Errorf("Identity(%q) = %+v %v", c.user, got, err)
		}
	}
	a, _ := p.Identity(map[string]string{"username": "Someone@Example.com", "password": "1"})
	b, _ := p.Identity(map[string]string{"username": " someone@example.com ", "password": "2"})
	if a.Hash == "" || a.Hash != b.Hash || len(a.Hash) != 64 {
		t.Errorf("hash = %q %q", a.Hash, b.Hash)
	}
}

func TestICloudArtifactDirIsPerCredential(t *testing.T) {
	cid := id.Nth(5)
	got := ops.ICloud{StateDir: "/state/cloud"}.DefaultArtifactDir(cid)
	if want := filepath.Join("/state/cloud", "icloud", cid.String()); got != want {
		t.Errorf("dir = %s, want %s", got, want)
	}
}

// The inputs are checked before any request is made, with the old messages.
func TestICloudRefusalsBeforeAnyRequest(t *testing.T) {
	p := ops.ICloud{}
	var dl wait.Deadline
	if _, err := p.Authenticate(dl, ops.AuthInput{Inputs: map[string]string{"username": "u"}}); err == nil || err.Error() != "username and password are required" {
		t.Errorf("no password: %v", err)
	}
	if _, err := p.VerifyChallenge(dl, ops.ChallengeInput{}); err == nil || err.Error() != "pending iCloud authentication state is unavailable" {
		t.Errorf("no pending state: %v", err)
	}
	if _, err := p.VerifyChallenge(dl, ops.ChallengeInput{Pending: 1, Inputs: map[string]string{"code": " "}}); err == nil || err.Error() != "pending iCloud authentication state is unavailable" {
		t.Errorf("foreign pending state: %v", err)
	}
	if _, err := p.NewImporter(dl, cloudCredential("")); err == nil || err.Error() != "cloud credential has no artifact directory" {
		t.Errorf("no artifact dir: %v", err)
	}
	if _, err := p.NewImporter(dl, cloudCredential("/x")); err != nil {
		t.Errorf("importer: %v", err)
	}
}

func TestRegistryKeepsOrderAndRefusesUnknown(t *testing.T) {
	r := ops.NewRegistry(ops.ICloud{}, &fakeProvider{})
	if got := r.Descriptors(); len(got) != 2 || got[0].ID != ops.KindICloud || got[1].ID != "fake" {
		t.Fatalf("descriptors = %+v", got)
	}
	if _, err := r.Get("zzz"); !errors.Is(err, ops.ErrUnsupportedProvider) {
		t.Errorf("unknown = %v", err)
	}
	if _, err := (*ops.Registry)(nil).Get("icloud"); err == nil {
		t.Error("nil registry answered")
	}
}
