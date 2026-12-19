package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
)

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	return catalogtest.Open(t, store.Schema)
}

func write[T any](t *testing.T, d *catalogtest.DB, w db.Write[T]) T {
	t.Helper()
	v, err := catalogtest.Write(t, d, w)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return v
}

func writeErr[T any](t *testing.T, d *catalogtest.DB, w db.Write[T], want error) {
	t.Helper()
	if _, err := catalogtest.Write(t, d, w); !errors.Is(err, want) {
		t.Fatalf("write error = %v, want %v", err, want)
	}
}

func read[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) T {
	t.Helper()
	v, err := catalogtest.Read(t, d, r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return v
}

// count is a SELECT COUNT(*) of the catalog, for what a refusal must not change.
func count(t *testing.T, d *catalogtest.DB, query string, args ...any) int64 {
	t.Helper()
	return read(t, d, func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	})
}

var users store.Users

// register creates an account with a fixed handle derived from its name.
func register(t *testing.T, d *catalogtest.DB, name string) auth.User {
	t.Helper()
	r := write(t, d, users.Register(store.Registration{Username: name, PasswordHash: "hash-" + name, UserHandle: []byte("handle-" + name)}))
	return r.User
}

var epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

const ttl = 168 * time.Hour

// issue gives a user a fresh session with the given token.
func issue(t *testing.T, d *catalogtest.DB, u auth.User, token string) auth.TokenRow {
	t.Helper()
	return write(t, d, store.RefreshTokens{}.Issue(store.Issue{User: u.ID, Token: token, TTL: ttl, AuthVersion: u.AuthVersion, Assurance: auth.AssurancePassword}))
}

func revoked(t *testing.T, d *catalogtest.DB, token string) bool {
	t.Helper()
	l := read(t, d, store.RefreshTokens{}.ByToken(token))
	if !l.Found {
		t.Fatalf("no row for token %q", token)
	}
	return l.Row.Revoked
}

func catalogtestRead[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) (T, error) {
	t.Helper()
	return catalogtest.Read(t, d, r)
}

// enableTOTP makes a user's TOTP enabled through the real setup path, with the
// sealed secret "sealed-"+secret, and returns the account after.
func enableTOTP(t *testing.T, d *catalogtest.DB, u auth.User, secret string) store.Enabled {
	t.Helper()
	proofToken := "setup-proof-" + secret + u.Username
	issueProof(t, d, u, auth.PurposeTOTPSetup, proofToken)
	started := write(t, d, store.TOTPEnrollments{}.Begin(store.NewSetup{User: u.ID, SecurityToken: proofToken, SecretCiphertext: []byte("sealed-" + secret)}))
	var rs auth.RecoverySet
	for i := 0; !rs.Full(); i++ {
		raw := []byte{byte(i), byte(i * 3), byte(i * 5), byte(i * 7), byte(i * 11), byte(i * 13), byte(i * 17), byte(i * 19)}
		rs.Add(raw)
	}
	return write(t, d, store.TOTPEnrollments{}.Enable(store.Enabling{User: u.ID, Token: started.Token, Step: 100, RecoveryHashes: rs.Hashes}))
}

// issueProof issues a proof; when the account has TOTP it presents the next
// unused step as the factor.
func issueProof(t *testing.T, d *catalogtest.DB, u auth.User, purpose auth.SecurityPurpose, token string) {
	t.Helper()
	cur := read(t, d, users.ByID(u.ID))
	req := store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash(token), Purpose: purpose}
	if cred := read(t, d, store.Factors{}.TOTP(u.ID)); cred.Found {
		req.Method, req.TOTPStep, req.TOTPMatched = "totp", cred.LastUsedStep+1, true
	}
	write(t, d, store.SecurityVerifications{}.Issue(req))
}
