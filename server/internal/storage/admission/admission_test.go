package admission

import (
	"reflect"
	"testing"

	"server/internal/storage"
	"server/internal/storage/storagestate"
)

func TestOpenOriginalAdmissionIgnoresPauseAndWritePolicy(t *testing.T) {
	paused := storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityPaused,
		PauseReason:  "manual",
	}
	got := OpenOriginal(paused)
	if !got.Allowed || len(got.Reasons) != 0 {
		t.Fatalf("open original while paused = %+v, want allowed", got)
	}

	lowSpace := paused
	lowSpace.PauseReason = "low_space"
	got = OpenOriginal(lowSpace)
	if !got.Allowed || len(got.Reasons) != 0 {
		t.Fatalf("open original while low_space = %+v, want allowed", got)
	}

	scanning := storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityScanning,
	}
	got = OpenOriginal(scanning)
	if !got.Allowed {
		t.Fatalf("open original while scanning = %+v, want allowed", got)
	}
}

func TestOpenOriginalAdmissionUsesOwnReachability(t *testing.T) {
	cases := []struct {
		reachability storagestate.RepositoryReachability
		want         []string
	}{
		{storagestate.RepositoryReachabilityActive, nil},
		{storagestate.RepositoryReachabilityOffline, []string{Offline}},
		{storagestate.RepositoryReachabilityIdentityError, []string{IdentityError}},
		{storagestate.RepositoryReachabilityRecoveryRequired, []string{RecoveryRequired}},
		{storagestate.RepositoryReachabilityMaintenance, []string{Busy}},
	}
	for _, test := range cases {
		got := OpenOriginal(storage.Repository{Reachability: test.reachability})
		if test.want == nil {
			if !got.Allowed || len(got.Reasons) != 0 {
				t.Fatalf("reachability %s = %+v, want allowed", test.reachability, got)
			}
			continue
		}
		if got.Allowed || !reflect.DeepEqual(got.Reasons, test.want) {
			t.Fatalf("reachability %s = %+v, want reasons %v", test.reachability, got, test.want)
		}
	}
}

func TestUploadAdmissionKeepsPauseAndSpaceDistinctFromVerification(t *testing.T) {
	scanning := storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityScanning,
	}
	got := Upload(scanning, WriteFacts{})
	if !got.Allowed {
		t.Fatalf("upload during verification = %+v, want allowed", got)
	}

	manual := storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityPaused,
		PauseReason:  "manual",
	}
	got = Upload(manual, WriteFacts{})
	if got.Allowed || !reflect.DeepEqual(got.Reasons, []string{Paused}) {
		t.Fatalf("manual pause upload = %+v", got)
	}

	lowSpace := manual
	lowSpace.PauseReason = "low_space"
	got = Upload(lowSpace, WriteFacts{})
	if got.Allowed || !reflect.DeepEqual(got.Reasons, []string{LowSpace}) {
		t.Fatalf("low_space pause upload = %+v", got)
	}

	offline := storage.Repository{Reachability: storagestate.RepositoryReachabilityOffline}
	got = Upload(offline, WriteFacts{Known: true, Writable: false, SpaceKnown: true, LowSpace: true})
	if got.Allowed || !reflect.DeepEqual(got.Reasons, []string{Offline, ReadOnly, LowSpace}) {
		t.Fatalf("offline unwritable low-space upload = %+v", got)
	}
}

func TestUploadAdmissionUnknownWriteFactsDoNotInventReadOnly(t *testing.T) {
	active := storage.Repository{
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityIdle,
	}
	got := Upload(active, WriteFacts{})
	if !got.Allowed || len(got.Reasons) != 0 {
		t.Fatalf("catalog-only upload admission = %+v, want unrestricted", got)
	}
}

func TestWriteFactsFromCapacityDistinguishesReadOnlyFromLowSpace(t *testing.T) {
	empty := WriteFactsFromCapacity(storage.CapacityDecision{})
	if empty != (WriteFacts{}) {
		t.Fatalf("zero capacity decision = %+v, want empty write facts", empty)
	}

	readOnly := WriteFactsFromCapacity(storage.CapacityDecision{
		Allowed: false, CapacityKnown: true, Writable: false,
		RepositoryID: "repo", RepositoryPath: "/tmp/repo",
	})
	if !readOnly.Known || readOnly.Writable || !readOnly.SpaceKnown || readOnly.LowSpace {
		t.Fatalf("read-only facts = %+v", readOnly)
	}

	lowSpace := WriteFactsFromCapacity(storage.CapacityDecision{
		Allowed: false, CapacityKnown: true, Writable: true,
		RepositoryID: "repo", RepositoryPath: "/tmp/repo",
	})
	if !lowSpace.Known || !lowSpace.Writable || !lowSpace.SpaceKnown || !lowSpace.LowSpace {
		t.Fatalf("low-space facts = %+v", lowSpace)
	}

	unknown := WriteFactsFromCapacity(storage.CapacityDecision{
		Allowed: true, CapacityKnown: false, Writable: true,
		RepositoryID: "repo", RepositoryPath: "/tmp/repo",
	})
	if !unknown.Known || !unknown.Writable || unknown.SpaceKnown || unknown.LowSpace {
		t.Fatalf("unknown-space facts = %+v", unknown)
	}
}
