package auth

import (
	"testing"
	"time"
)

func TestUsedLedger(t *testing.T) {
	l := NewUsedLedger(2)
	exp := t0.Add(5 * time.Minute)
	if !l.Spend("a", exp, t0) || l.Spend("a", exp, t0) || !l.Spent("a", t0) {
		t.Fatal("a token is spent once")
	}
	if l.Spent("a", exp) || l.Spent("b", t0) {
		t.Fatal("a token past its expiry would be refused as expired anyway; an unseen one is not spent")
	}
	if !l.Spend("b", exp, t0) {
		t.Fatal("room for a second")
	}
	if l.Spend("c", exp, t0) || l.Len() != 2 {
		t.Fatal("a full ledger refuses a new spend (fail closed) and does not evict")
	}
	if !l.Spend("c", exp.Add(time.Hour), exp) || l.Len() != 1 {
		t.Fatal("expired entries are dropped when room is needed")
	}
	if l := NewUsedLedger(0); !l.Spend("x", exp, t0) {
		t.Fatal("a non-positive bound is one")
	}
}

func TestUsedLedgerReleaseAndRetryAfter(t *testing.T) {
	l := NewUsedLedger(2)
	if l.RetryAfter(t0) != 0 {
		t.Fatal("none held")
	}
	l.Spend("a", t0.Add(5*time.Minute), t0)
	l.Spend("b", t0.Add(2*time.Minute), t0)
	if got := l.RetryAfter(t0.Add(time.Minute)); got != time.Minute {
		t.Fatalf("earliest expiry: %v", got)
	}
	if l.Spend("c", t0.Add(time.Hour), t0) {
		t.Fatal("full")
	}
	l.Release("b")
	if l.Len() != 1 || l.Spent("b", t0) || !l.Spend("b", t0.Add(2*time.Minute), t0) {
		t.Fatal("a released id may be spent again")
	}
	l.Release("absent")
	if got := l.RetryAfter(t0.Add(3 * time.Minute)); got != 2*time.Minute {
		t.Fatalf("an expired entry does not count: %v", got)
	}
	if l.RetryAfter(t0.Add(time.Hour)) != 0 {
		t.Fatal("all expired")
	}
}
