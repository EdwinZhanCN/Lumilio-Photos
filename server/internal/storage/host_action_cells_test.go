package storage

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

// refusalOf says err is cause joined with the refusal of host-action's cell
// (from, ev).
func refusalOf(err, cause error, from HostActionState, ev HostActionEvent) bool {
	var r *table.Refusal
	return errors.Is(err, cause) && errors.As(err, &r) && r.Machine == "host-action" && r.State == string(from) && r.Event == string(ev)
}

// existingHostActionStates are the rows of host-action that a task is in.
func existingHostActionStates() []HostActionState {
	return HostActionTable.States()[1:]
}

func in[T comparable](v T, set ...T) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// The nonce refusal is in C and D, and in E and F (the native execute), of
// every existing row, and in no other column; a right nonce is no refusal
// (amendment 534; host_action.go:299-301, :514-516).
func TestDecideHostActionNonceCellByCell(t *testing.T) {
	for _, s := range existingHostActionStates() {
		for _, ev := range HostActionTable.Events() {
			if err := DecideHostActionNonce(s, ev, true); err != nil {
				t.Errorf("%s x %s with the right nonce = %v", s, ev, err)
			}
			err := DecideHostActionNonce(s, ev, false)
			named := in(ev, HostActionOnCBindVersion, HostActionOnDNativeExecute, HostActionOnEResumeRiskAcked, HostActionOnFResumeRiskNotAcked)
			switch {
			case named && !refusalOf(err, ErrHostActionNonceInvalid, s, ev):
				t.Errorf("%s x %s with a wrong nonce = %v, want ErrHostActionNonceInvalid with the cell's refusal", s, ev, err)
			case !named && (err == nil || errors.Is(err, ErrHostActionNonceInvalid)):
				t.Errorf("%s x %s names no nonce refusal, yet = %v", s, ev, err)
			}
		}
	}
}

// The owner refusal is in E, F, G, G2 and H of every existing row and in no
// other column. The Desktop, and the administrator who created the task, are
// not refused; a task whose actor is gone refuses every administrator
// (api/storage/hostactions.go:184-207; amendment 534).
func TestDecideHostActionOwnerCellByCell(t *testing.T) {
	alice := int64(7)
	for _, s := range existingHostActionStates() {
		mine := HostAction{State: s, ActorUserID: &alice}
		orphan := HostAction{State: s}
		for _, ev := range HostActionTable.Events() {
			if err := DecideHostActionOwner(mine, ev, AdminCaller(alice)); err != nil {
				t.Errorf("%s x %s by its creator = %v", s, ev, err)
			}
			if err := DecideHostActionOwner(orphan, ev, DesktopCaller()); err != nil {
				t.Errorf("%s x %s by the Desktop = %v", s, ev, err)
			}
			named := in(ev, HostActionOnEResumeRiskAcked, HostActionOnFResumeRiskNotAcked, HostActionOnGResolveIdentity,
				HostActionOnG2ResolveIdentityNotAllowed, HostActionOnHCancel)
			for _, c := range []struct {
				a      HostAction
				caller HostCaller
			}{{mine, AdminCaller(8)}, {orphan, AdminCaller(alice)}} {
				err := DecideHostActionOwner(c.a, ev, c.caller)
				switch {
				case named && !refusalOf(err, ErrHostActionNotOwned, s, ev):
					t.Errorf("%s x %s by another = %v, want ErrHostActionNotOwned with the cell's refusal", s, ev, err)
				case !named && (err == nil || errors.Is(err, ErrHostActionNotOwned)):
					t.Errorf("%s x %s names no owner refusal, yet = %v", s, ev, err)
				}
			}
		}
	}
}

// The owner and nonce refusals come first in their cells: the owner refusal
// before everything, the nonce refusal before the status (amendment 534).
func TestHostActionOwnerAndNonceRefusalsComeFirst(t *testing.T) {
	for _, s := range existingHostActionStates() {
		for _, ev := range HostActionTable.Events() {
			_, err := HostActionTable.Step(s, ev)
			var r *table.Refusal
			if !errors.As(err, &r) {
				continue
			}
			first, ok := map[HostActionEvent]string{
				HostActionOnCBindVersion:                hostActionDesktopNonceRefusal,
				HostActionOnDNativeExecute:              hostActionDesktopNonceRefusal,
				HostActionOnEResumeRiskAcked:            hostActionOwnerRefusal + " ; " + hostActionExecuteNonceRefusal,
				HostActionOnFResumeRiskNotAcked:         hostActionOwnerRefusal + " ; " + hostActionExecuteNonceRefusal,
				HostActionOnGResolveIdentity:            hostActionOwnerRefusal,
				HostActionOnG2ResolveIdentityNotAllowed: hostActionOwnerRefusal,
				HostActionOnHCancel:                     hostActionCancelOwnerRefusal,
			}[ev]
			if ok && r.Reason != first && !hasPrefix(r.Reason, first+" ; ") {
				t.Errorf("%s x %s: %q does not come first: %q", s, ev, first, r.Reason)
			}
		}
	}
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

// The create: no row is `(none)` x N Create (pending); a row of the same
// request is A, unchanged; another request is B's refusal.
func TestDecideHostActionCreate(t *testing.T) {
	if s, err := DecideHostActionCreate(false, "", false); err != nil || s != HostActionPending {
		t.Fatalf("(none) x N Create = %s, %v", s, err)
	}
	for _, s := range existingHostActionStates() {
		if got, err := DecideHostActionCreate(true, s, true); err != nil || got != s {
			t.Errorf("%s x A = %s, %v", s, got, err)
		}
		if _, err := DecideHostActionCreate(true, s, false); !refusalOf(err, ErrHostActionConflict, s, HostActionOnBCreateConflict) {
			t.Errorf("%s x B = %v", s, err)
		}
	}
}

// An action id that names no row is the (none) row's cell: not found, but
// the Desktop's cancel, whose statement matched no row, is not pending.
func TestDecideHostActionMiss(t *testing.T) {
	for _, ev := range []HostActionEvent{HostActionOnCBindVersion, HostActionOnDNativeExecute, HostActionOnEResumeRiskAcked,
		HostActionOnFResumeRiskNotAcked, HostActionOnGResolveIdentity, HostActionOnG2ResolveIdentityNotAllowed, HostActionOnHCancel,
		HostActionOnIRunSucceeds, HostActionOnJRunFails, HostActionOnK1RunStopsForRisk, HostActionOnK2RunStopsForIdentity} {
		if err := DecideHostActionMiss(ev, AdminCaller(1)); !refusalOf(err, ErrHostActionNotFound, HostActionNone, ev) {
			t.Errorf("(none) x %s = %v", ev, err)
		}
	}
	if err := DecideHostActionMiss(HostActionOnHCancel, DesktopCaller()); !refusalOf(err, ErrHostActionNotPending, HostActionNone, HostActionOnHCancel) ||
		errors.Is(err, ErrHostActionNotFound) {
		t.Errorf("the Desktop's cancel of no row = %v", err)
	}
	for _, ev := range []HostActionEvent{HostActionOnLTTLElapses, HostActionOnMRestartRecovery, HostActionOnCancelDuringRun} {
		if err := DecideHostActionMiss(ev, DesktopCaller()); err != nil {
			t.Errorf("(none) x %s = %v, want nothing written", ev, err)
		}
	}
	if err := DecideHostActionMiss(HostActionOnNCreate, DesktopCaller()); err == nil || errors.Is(err, ErrHostActionNotFound) {
		t.Errorf("(none) x N Create inserts: it is no miss, yet = %v", err)
	}
}

// StepRefusal answers the cell's refusal only when the cell names it.
func TestStepRefusalNeedsTheCellToNameIt(t *testing.T) {
	cause := errors.New("cause")
	err := StepRefusal(HostActionTable, HostActionRunning, HostActionOnHCancel, "ErrHostActionNotPending", cause)
	if !refusalOf(err, cause, HostActionRunning, HostActionOnHCancel) {
		t.Fatalf("a named refusal after a backquote = %v", err)
	}
	for _, c := range []struct {
		from HostActionState
		ev   HostActionEvent
		name string
	}{
		{HostActionRunning, HostActionOnHCancel, "ErrHostActionNonceInvalid"},   // refuses, names another
		{HostActionPending, HostActionOnACreateReplay, "ErrHostActionConflict"}, // no refusal at all
		{HostActionPending, HostActionOnHCancel, "cancel"},                      // not a prefix of a refusal
	} {
		err := StepRefusal(HostActionTable, c.from, c.ev, c.name, cause)
		var r *table.Refusal
		if err == nil || errors.Is(err, cause) || errors.As(err, &r) {
			t.Errorf("%s x %s naming %q = %v, want an error that is neither", c.from, c.ev, c.name, err)
		}
	}
}
