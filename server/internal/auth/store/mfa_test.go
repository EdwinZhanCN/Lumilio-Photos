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

var (
	proofs  store.SecurityVerifications
	setups  store.TOTPEnrollments
	factors store.Factors
	mfa     store.MFA
	codes   store.RecoveryCodes
	passkey store.Passkeys
)

func proof(t *testing.T, d *catalogtest.DB, u auth.User, purpose auth.SecurityPurpose, token string) {
	t.Helper()
	issueProof(t, d, u, purpose, token)
}

func proofWithFactor(t *testing.T, d *catalogtest.DB, u auth.User, purpose auth.SecurityPurpose, token string, step int64) {
	t.Helper()
	cur := read(t, d, users.ByID(u.ID))
	write(t, d, proofs.Issue(store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash(token), Purpose: purpose,
		Method: "totp", TOTPStep: step, TOTPMatched: true}))
}

func TestProofLifecycle(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issued := write(t, d, proofs.Issue(store.ProofRequest{User: u.ID, VerifiedHash: "hash-alex", TokenHash: store.TokenHash("tok"), Purpose: auth.PurposeTOTPSetup}))
	if !issued.ExpiresAt.Equal(epoch.Add(auth.SecurityVerificationTTL)) {
		t.Fatalf("%v", issued.ExpiresAt)
	}
	writeErr(t, d, proofs.Issue(store.ProofRequest{User: u.ID, VerifiedHash: "wrong", TokenHash: store.TokenHash("x"), Purpose: auth.PurposeTOTPSetup}), auth.ErrInvalidCurrentSecret)
	writeErr(t, d, proofs.Issue(store.ProofRequest{User: u.ID, VerifiedHash: "hash-alex", TokenHash: store.TokenHash("x"), Purpose: "login"}), auth.ErrInvalidSecurityProof)
	writeErr(t, d, proofs.Issue(store.ProofRequest{User: 999, VerifiedHash: "hash-alex", TokenHash: store.TokenHash("x"), Purpose: auth.PurposeTOTPSetup}), auth.ErrUserNotFound)

	secret := []byte("sealed")
	// A proof of another purpose, an unknown token and an empty one are refused
	// and leave the proof usable (ConsumeWrongPurpose: issued stays issued).
	for _, token := range []string{"nope", ""} {
		writeErr(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: token, SecretCiphertext: secret}), auth.ErrInvalidSecurityProof)
	}
	proof(t, d, u, auth.PurposeTOTPDisable, "other")
	writeErr(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "other", SecretCiphertext: secret}), auth.ErrInvalidSecurityProof)
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE consumed_at IS NULL"); n != 2 {
		t.Fatalf("a refused consume spends nothing: %d unconsumed", n)
	}
	write(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "tok", SecretCiphertext: secret}))
	writeErr(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "tok", SecretCiphertext: secret}), auth.ErrInvalidSecurityProof) // ReusePresented
}

func TestProofExpiresByTimeAndByVersion(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	proof(t, d, u, auth.PurposeTOTPSetup, "late")
	d.SetNow(epoch.Add(auth.SecurityVerificationTTL))
	writeErr(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "late", SecretCiphertext: []byte("s")}), auth.ErrInvalidSecurityProof)

	d.SetNow(epoch)
	proof(t, d, u, auth.PurposeTOTPSetup, "versioned")
	write(t, d, users.ChangePassword(store.PasswordChange{User: u.ID, VerifiedHash: "hash-alex", NewHash: "n"}))
	writeErr(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "versioned", SecretCiphertext: []byte("s")}), auth.ErrInvalidSecurityProof)
}

func TestProofOfAnotherUserIsRefused(t *testing.T) {
	d := open(t)
	a := register(t, d, "alex")
	b := register(t, d, "bob")
	proof(t, d, a, auth.PurposeTOTPSetup, "alex-token")
	writeErr(t, d, setups.Begin(store.NewSetup{User: b.ID, SecurityToken: "alex-token", SecretCiphertext: []byte("s")}), auth.ErrInvalidSecurityProof)
}

func TestSetupAndEnable(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "session")
	proof(t, d, u, auth.PurposeTOTPSetup, "p1")
	first := write(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "p1", SecretCiphertext: []byte("sealed-1")}))
	if !first.ExpiresAt.Equal(epoch.Add(auth.TOTPSetupTTL)) || first.Token == "" {
		t.Fatalf("%+v", first)
	}
	// Beginning again deletes the first (BeginSetupAgain: pending -> deleted).
	proof(t, d, u, auth.PurposeTOTPSetup, "p2")
	second := write(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "p2", SecretCiphertext: []byte("sealed-2")}))
	if n := count(t, d, "SELECT COUNT(*) FROM pending_totp_enrollments"); n != 1 {
		t.Fatalf("one setup per user: %d", n)
	}
	pending := func(token string, at time.Time) ([]byte, error) {
		return catalogtest.Read(t, d, setups.Pending(u.ID, token, at))
	}
	if _, err := pending(first.Token, epoch); !errors.Is(err, auth.ErrExpiredMFAToken) {
		t.Fatalf("the replaced setup is gone: %v", err)
	}
	if secret, err := pending(second.Token, epoch); err != nil || string(secret) != "sealed-2" {
		t.Fatalf("%q %v", secret, err)
	}
	if _, err := pending("not-a-uuid", epoch); !errors.Is(err, auth.ErrInvalidMFAToken) {
		t.Fatalf("%v", err)
	}
	if _, err := pending(second.Token, epoch.Add(auth.TOTPSetupTTL)); !errors.Is(err, auth.ErrExpiredMFAToken) {
		t.Fatalf("expired: %v", err)
	}

	var rs auth.RecoverySet
	for i := 0; !rs.Full(); i++ {
		rs.Add([]byte{byte(i), 1, 2, 3, byte(i * 5), 6, 7, byte(i * 9)})
	}
	writeErr(t, d, setups.Enable(store.Enabling{User: u.ID, Token: "not-a-uuid", Step: 7, RecoveryHashes: rs.Hashes}), auth.ErrInvalidMFAToken)
	if n := count(t, d, "SELECT COUNT(*) FROM user_mfa_totp_credentials"); n != 0 {
		t.Fatal("a refused enable writes nothing")
	}
	done := write(t, d, setups.Enable(store.Enabling{User: u.ID, Token: second.Token, Step: 7, RecoveryHashes: rs.Hashes}))
	if done.User.AuthVersion != u.AuthVersion+1 || !done.Status.TOTPEnabled || done.Status.RecoveryCodesRemaining != 10 || done.Status.RecoveryCodesGeneratedAt.IsZero() {
		t.Fatalf("%+v", done)
	}
	if !revoked(t, d, "session") {
		t.Fatal("an enable revokes the user's sessions")
	}
	cred := read(t, d, factors.TOTP(u.ID))
	if !cred.Found || string(cred.SecretCiphertext) != "sealed-2" || cred.LastUsedStep != 7 {
		t.Fatalf("%+v", cred)
	}
	// consumed -> refused (the setup cannot be enabled twice).
	writeErr(t, d, setups.Enable(store.Enabling{User: u.ID, Token: second.Token, Step: 8, RecoveryHashes: rs.Hashes}), auth.ErrExpiredMFAToken)
	if cred := read(t, d, factors.TOTP(u.ID)); cred.LastUsedStep != 7 {
		t.Fatal("a refused enable changes nothing")
	}
}

func TestEnableAgainReplacesTheCredentialAndKeepsPasskeys(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	enableTOTP(t, d, u, "one")
	addPasskey(t, d, u, "pk1", "c1")
	again := enableTOTP(t, d, u, "two")
	if again.Status.PasskeyCount != 1 || !again.Status.TOTPEnabled {
		t.Fatalf("passkeys are kept: %+v", again.Status)
	}
	if n := count(t, d, "SELECT credential_version FROM user_mfa_totp_credentials WHERE user_id = ?1", int64(u.ID)); n != 2 {
		t.Fatalf("credential_version = %d", n)
	}
	if cred := read(t, d, factors.TOTP(u.ID)); string(cred.SecretCiphertext) != "sealed-two" {
		t.Fatal("the secret is replaced")
	}
}

func TestSetupIsRefusedWhenAnotherUsersOrStale(t *testing.T) {
	d := open(t)
	a := register(t, d, "alex")
	b := register(t, d, "bob")
	proof(t, d, a, auth.PurposeTOTPSetup, "pa")
	s := write(t, d, setups.Begin(store.NewSetup{User: a.ID, SecurityToken: "pa", SecretCiphertext: []byte("x")}))
	writeErr(t, d, setups.Enable(store.Enabling{User: b.ID, Token: s.Token, Step: 1, RecoveryHashes: []string{"h"}}), auth.ErrExpiredMFAToken)
	// An auth_version bump (a password change) expires the setup.
	write(t, d, users.ChangePassword(store.PasswordChange{User: a.ID, VerifiedHash: "hash-alex", NewHash: "n"}))
	writeErr(t, d, setups.Enable(store.Enabling{User: a.ID, Token: s.Token, Step: 1, RecoveryHashes: []string{"h"}}), auth.ErrExpiredMFAToken)
}

func TestTOTPFactorIsSpentWithTheProof(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	enableTOTP(t, d, u, "s") // last step 100
	// Step 100 is a replay: the proof is refused and not created.
	cur := read(t, d, users.ByID(u.ID))
	req := store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash("t"), Purpose: auth.PurposeTOTPDisable, Method: "totp", TOTPStep: 100, TOTPMatched: true}
	factorRefused(t, d, req)
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE purpose = 'totp_disable'"); n != 0 {
		t.Fatal("no proof without the factor")
	}
	// A code that matches no step is TotpCodeWrong: refused as the proof's
	// refusal, nothing written, the step unused (amendment 511).
	req.TOTPStep, req.TOTPMatched = 101, false
	factorRefused(t, d, req)
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE purpose = 'totp_disable'"); n != 0 {
		t.Fatal("no proof for a wrong code")
	}
	if cred := read(t, d, factors.TOTP(u.ID)); cred.LastUsedStep != 100 {
		t.Fatalf("a wrong code records no step: %d", cred.LastUsedStep)
	}
	req.TOTPMatched = true
	write(t, d, proofs.Issue(req))
	if cred := read(t, d, factors.TOTP(u.ID)); cred.LastUsedStep != 101 {
		t.Fatalf("the step is recorded: %d", cred.LastUsedStep)
	}
	req.TokenHash = store.TokenHash("t2")
	factorRefused(t, d, req) // the same step again
	req.Method = ""
	writeErr(t, d, proofs.Issue(req), auth.ErrInvalidSecurityProof) // TOTP is on and no factor
	req.Method, req.RecoveryHash = "recovery_code", "no-such"
	factorRefused(t, d, req)
}

// factorRefused issues req and wants the factor's refusal answered as the
// proof's: ErrInvalidSecurityProof, with the factor's ErrInvalidMFACode still
// matchable under it, as the security-verification handler maps either to
// auth/mfa-invalid.
func factorRefused(t *testing.T, d *catalogtest.DB, req store.ProofRequest) {
	t.Helper()
	_, err := catalogtest.Write(t, d, proofs.Issue(req))
	if !errors.Is(err, auth.ErrInvalidSecurityProof) || !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("factor refusal = %v, want both %v and %v", err, auth.ErrInvalidSecurityProof, auth.ErrInvalidMFACode)
	}
}

func TestRecoveryCodeIsSpentOnceWithTheProof(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	enabled := enableTOTP(t, d, u, "s")
	_ = enabled
	hash := auth.HashRecoveryCode(firstCode(t))
	cur := read(t, d, users.ByID(u.ID))
	req := store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash("r1"), Purpose: auth.PurposeRecoveryRegenerate, Method: "recovery_code", RecoveryHash: hash}
	write(t, d, proofs.Issue(req))
	if n := read(t, d, codes.Remaining(u.ID)); n != 9 {
		t.Fatalf("remaining = %d", n)
	}
	req.TokenHash = store.TokenHash("r2")
	factorRefused(t, d, req) // used -> refused
	if n := read(t, d, codes.Remaining(u.ID)); n != 9 {
		t.Fatalf("a refused consume spends nothing: %d", n)
	}
}

// firstCode is the first code enableTOTP generates.
func firstCode(t *testing.T) string {
	t.Helper()
	var rs auth.RecoverySet
	for i := 0; !rs.Full(); i++ {
		rs.Add([]byte{byte(i), byte(i * 3), byte(i * 5), byte(i * 7), byte(i * 11), byte(i * 13), byte(i * 17), byte(i * 19)})
	}
	return rs.Codes[0]
}

func TestDisableTOTPDropsEveryFactor(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	writeErr(t, d, mfa.DisableTOTP(u.ID, "x"), auth.ErrMFANotEnabled)
	enableTOTP(t, d, u, "s")
	addPasskey(t, d, u, "pk", "c1")
	issue(t, d, read(t, d, users.ByID(u.ID)), "session")
	writeErr(t, d, mfa.DisableTOTP(u.ID, "missing"), auth.ErrInvalidSecurityProof)
	if st := read(t, d, factors.Status(u.ID)); !st.TOTPEnabled {
		t.Fatal("a refused disable changes nothing")
	}
	proofWithFactor(t, d, u, auth.PurposeTOTPDisable, "dis", 200)
	got := write(t, d, mfa.DisableTOTP(u.ID, "dis"))
	if got.Status.TOTPEnabled || got.Status.PasskeyCount != 0 || got.Status.RecoveryCodesRemaining != 0 {
		t.Fatalf("a passkey never exists without TOTP: %+v", got.Status)
	}
	cur := read(t, d, users.ByID(u.ID))
	if got.User.AuthVersion != cur.AuthVersion || !revoked(t, d, "session") {
		t.Fatal("the version advances and the sessions end")
	}
}

func TestRegenerateRecoveryCodes(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	writeErr(t, d, codes.Regenerate(u.ID, "x", []string{"h"}), auth.ErrMFANotEnabled)
	enableTOTP(t, d, u, "s")
	d.SetNow(epoch.Add(time.Hour))
	proofWithFactor(t, d, u, auth.PurposeRecoveryRegenerate, "reg", 300)
	var rs auth.RecoverySet
	for i := 0; !rs.Full(); i++ {
		rs.Add([]byte{9, byte(i), 2, byte(i * 3), 5, byte(i * 7), 1, byte(i * 11)})
	}
	got := write(t, d, codes.Regenerate(u.ID, "reg", rs.Hashes))
	if got.Status.RecoveryCodesRemaining != 10 || !got.GeneratedAt.Equal(epoch.Add(time.Hour)) {
		t.Fatalf("%+v", got)
	}
	// The old set is gone: its first code no longer works.
	cur := read(t, d, users.ByID(u.ID))
	writeErr(t, d, mfa.VerifyLogin(store.LoginFactor{User: u.ID, ClaimVersion: cur.AuthVersion, Method: "recovery_code", RecoveryHash: auth.HashRecoveryCode(firstCode(t))}), auth.ErrInvalidMFACode)
}

func TestVerifyLogin(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	writeErr(t, d, mfa.VerifyLogin(store.LoginFactor{User: u.ID, ClaimVersion: 0, Method: "totp", TOTPStep: 1, TOTPMatched: true}), auth.ErrInvalidMFAToken)
	enableTOTP(t, d, u, "s") // step 100, version 1
	cur := read(t, d, users.ByID(u.ID))
	login := func(version int64, method string, step int64, hash string) store.LoginFactor {
		return store.LoginFactor{User: u.ID, ClaimVersion: version, Method: method, TOTPStep: step, TOTPMatched: method == "totp", RecoveryHash: hash}
	}
	// A code that matches no step is TotpCodeWrong: refused, the step unused
	// (amendment 511).
	wrong := login(cur.AuthVersion, "totp", 101, "")
	wrong.TOTPMatched = false
	writeErr(t, d, mfa.VerifyLogin(wrong), auth.ErrInvalidMFACode)
	if cred := read(t, d, factors.TOTP(u.ID)); cred.LastUsedStep != 100 {
		t.Fatalf("a wrong code records no step: %d", cred.LastUsedStep)
	}
	writeErr(t, d, mfa.VerifyLogin(login(cur.AuthVersion-1, "totp", 101, "")), auth.ErrInvalidMFAToken) // a bump since the challenge
	writeErr(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "totp", 100, "")), auth.ErrInvalidMFACode)    // replay
	writeErr(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "bogus", 0, "")), auth.ErrInvalidMFACode)
	if got := read(t, d, users.ByID(u.ID)); !got.LastLogin.IsZero() {
		t.Fatal("a refused verify writes no last_login")
	}
	d.SetNow(epoch.Add(time.Minute))
	got := write(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "totp", 101, "")))
	if !got.LastLogin.Equal(epoch.Add(time.Minute)) {
		t.Fatalf("%+v", got)
	}
	writeErr(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "totp", 101, "")), auth.ErrInvalidMFACode) // the code is single use
	write(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "recovery_code", 0, auth.HashRecoveryCode(firstCode(t)))))
	writeErr(t, d, mfa.VerifyLogin(login(cur.AuthVersion, "recovery_code", 0, auth.HashRecoveryCode(firstCode(t)))), auth.ErrInvalidMFACode)
}

func addPasskey(t *testing.T, d *catalogtest.DB, u auth.User, token, credential string) store.Added {
	t.Helper()
	proof(t, d, u, auth.PurposePasskeyMutation, token)
	cur := read(t, d, users.ByID(u.ID))
	return write(t, d, mfa.AddPasskey(store.NewPasskey{User: u.ID, ClaimUser: u.ID, ClaimVersion: cur.AuthVersion, SecurityToken: token,
		Credential: store.Passkey{CredentialID: []byte(credential), PublicKey: []byte("pub-" + credential), SignCount: 1, Transports: []string{"usb"},
			AttestationType: "none", UserPresent: true, UserVerified: true}}))
}

func TestPasskeyLifecycle(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	// A passkey needs TOTP (ErrTOTPRequiredForPasskey).
	proof(t, d, u, auth.PurposePasskeyMutation, "early")
	writeErr(t, d, mfa.AddPasskey(store.NewPasskey{User: u.ID, ClaimUser: u.ID, ClaimVersion: 0, SecurityToken: "early",
		Credential: store.Passkey{CredentialID: []byte("c0"), PublicKey: []byte("k")}}), auth.ErrTOTPRequiredForPasskey)
	enableTOTP(t, d, u, "s")

	cur := read(t, d, users.ByID(u.ID))
	proof(t, d, u, auth.PurposePasskeyMutation, "stale-claim")
	writeErr(t, d, mfa.AddPasskey(store.NewPasskey{User: u.ID, ClaimUser: u.ID, ClaimVersion: cur.AuthVersion - 1, SecurityToken: "stale-claim",
		Credential: store.Passkey{CredentialID: []byte("c0"), PublicKey: []byte("k")}}), auth.ErrInvalidPasskeyChallenge)
	writeErr(t, d, mfa.AddPasskey(store.NewPasskey{User: u.ID, ClaimUser: 999, ClaimVersion: cur.AuthVersion, SecurityToken: "stale-claim",
		Credential: store.Passkey{CredentialID: []byte("c0"), PublicKey: []byte("k")}}), auth.ErrInvalidPasskeyChallenge)
	if n := count(t, d, "SELECT COUNT(*) FROM user_webauthn_credentials"); n != 0 {
		t.Fatal("a refused enrolment stores nothing")
	}

	issue(t, d, cur, "session")
	d.SetNow(epoch.Add(time.Minute))
	first := addPasskey(t, d, cur, "pk-1", "c1")
	if first.Count != 1 || first.Changed.User.AuthVersion != cur.AuthVersion+1 || !revoked(t, d, "session") || first.Passkey.ID == 0 ||
		len(first.Passkey.Transports) != 1 || !first.Passkey.UserVerified || !first.Passkey.CreatedAt.Equal(epoch.Add(time.Minute)) {
		t.Fatalf("%+v", first)
	}
	cur = read(t, d, users.ByID(u.ID))
	// The used proof cannot enrol a second one.
	writeErr(t, d, mfa.AddPasskey(store.NewPasskey{User: u.ID, ClaimUser: u.ID, ClaimVersion: cur.AuthVersion, SecurityToken: "pk-1",
		Credential: store.Passkey{CredentialID: []byte("c2"), PublicKey: []byte("k")}}), auth.ErrInvalidSecurityProof)
	second := addPasskey(t, d, cur, "pk-2", "c2")
	if second.Count != 2 {
		t.Fatalf("%+v", second)
	}
	list := read(t, d, passkey.List(u.ID))
	if len(list) != 2 || list[0].ID != first.Passkey.ID || list[1].ID != second.Passkey.ID || string(list[0].CredentialID) != "c1" {
		t.Fatalf("oldest first: %+v", list)
	}
	if st := read(t, d, factors.Status(u.ID)); st.PasskeyCount != 2 || st.AvailableMethods[0] != "passkey" {
		t.Fatalf("%+v", st)
	}

	// Delete: a stranger's id and a missing id are refused (the cell's
	// refusal, amendment 486); the proof is not spent. The proof is decided
	// first: a missing id with no valid proof is a proof refusal.
	stranger := register(t, d, "blake")
	enableTOTP(t, d, stranger, "t")
	theirs := addPasskey(t, d, read(t, d, users.ByID(stranger.ID)), "their-pk", "c9")
	cur = read(t, d, users.ByID(u.ID))
	writeErr(t, d, mfa.DeletePasskey(u.ID, 9999, "no-such-proof"), auth.ErrInvalidSecurityProof)
	proof(t, d, cur, auth.PurposePasskeyMutation, "del-1")
	writeErr(t, d, mfa.DeletePasskey(u.ID, 9999, "del-1"), auth.ErrPasskeyCredentialNotFound)
	writeErr(t, d, mfa.DeletePasskey(u.ID, theirs.Passkey.ID, "del-1"), auth.ErrPasskeyCredentialNotFound)
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE token_hash = ?1 AND consumed_at IS NULL", store.TokenHash("del-1")); n != 1 {
		t.Fatal("the transaction rolled back, so the proof is unspent")
	}
	if after := read(t, d, users.ByID(u.ID)); after.AuthVersion != cur.AuthVersion {
		t.Fatal("a refused delete does not advance auth_version")
	}
	if len(read(t, d, passkey.List(stranger.ID))) != 1 || len(read(t, d, passkey.List(u.ID))) != 2 {
		t.Fatal("a refused delete deletes nothing")
	}
	got := write(t, d, mfa.DeletePasskey(u.ID, first.Passkey.ID, "del-1"))
	if got.Status.PasskeyCount != 1 || !got.Status.TOTPEnabled {
		t.Fatalf("%+v", got.Status)
	}
	cur = read(t, d, users.ByID(u.ID))
	proof(t, d, cur, auth.PurposePasskeyMutation, "del-2")
	got = write(t, d, mfa.DeletePasskey(u.ID, second.Passkey.ID, "del-2"))
	if got.Status.PasskeyCount != 0 || !got.Status.TOTPEnabled {
		t.Fatalf("the last passkey leaves TOTP: %+v", got.Status)
	}
	cur = read(t, d, users.ByID(u.ID))
	proof(t, d, cur, auth.PurposePasskeyMutation, "del-3")
	writeErr(t, d, mfa.DeletePasskey(u.ID, second.Passkey.ID, "del-3"), auth.ErrPasskeyNotConfigured)
}

func TestPasskeyLogin(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	enableTOTP(t, d, u, "s")
	added := addPasskey(t, d, read(t, d, users.ByID(u.ID)), "pk", "c1")
	cur := read(t, d, users.ByID(u.ID))
	used := added.Passkey
	used.SignCount = 42
	used.Transports = []string{"internal", "hybrid"}
	d.SetNow(epoch.Add(time.Hour))
	got := write(t, d, mfa.PasskeyLogin(store.PasskeyUse{User: u.ID, ClaimVersion: cur.AuthVersion, Credential: used}))
	if !got.LastLogin.Equal(epoch.Add(time.Hour)) {
		t.Fatalf("%+v", got)
	}
	list := read(t, d, passkey.List(u.ID))
	if list[0].SignCount != 42 || len(list[0].Transports) != 2 || !list[0].LastUsedAt.Equal(epoch.Add(time.Hour)) {
		t.Fatalf("%+v", list[0])
	}
	writeErr(t, d, mfa.PasskeyLogin(store.PasskeyUse{User: u.ID, ClaimVersion: cur.AuthVersion - 1, Credential: used}), auth.ErrInvalidPasskeyChallenge)
	stranger := used
	stranger.CredentialID = []byte("unknown")
	writeErr(t, d, mfa.PasskeyLogin(store.PasskeyUse{User: u.ID, ClaimVersion: cur.AuthVersion, Credential: stranger}), auth.ErrPasskeyCredentialNotFound)
	writeErr(t, d, mfa.PasskeyLogin(store.PasskeyUse{User: 999, ClaimVersion: 0, Credential: used}), auth.ErrPasskeyNotConfigured)
}

func TestFactorsStatusRefusesInconsistentRows(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	if _, err := catalogtest.Write(t, d, func(tx db.Tx) (int, error) {
		_, err := tx.Exec("INSERT INTO user_webauthn_credentials (credential_id, user_id, public_key, created_at) VALUES (?1, ?2, ?3, ?4)",
			[]byte("c"), int64(u.ID), []byte("k"), db.TimeOf(tx.Now()))
		return 0, err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Read(t, d, factors.Status(u.ID)); !errors.Is(err, auth.ErrInvalidMFAState) {
		t.Fatalf("a passkey without TOTP: %v", err)
	}
}
