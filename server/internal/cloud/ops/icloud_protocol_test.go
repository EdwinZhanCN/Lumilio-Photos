package ops_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// fakeApple is the iCloud web services of a test: the identity service with the
// SRP sign-in and the SMS challenge, the setup service, and the photo database
// with the shapes of the old client's requests and answers. The SRP side is the
// textbook server of RFC 5054 written from the verifier, independent of the
// client's code.
type fakeApple struct {
	t      *testing.T
	srv    *httptest.Server
	salt   []byte
	verify *big.Int // v = g^x
	b      *big.Int
	pubB   *big.Int
	// twoFactor makes the account one that needs a code.
	twoFactor bool
	trusted   bool
	code      string
	password  string
	// calls is the request lines seen, in order.
	calls []string
	// photos is the library: masters in order.
	photos []fakeMaster
	// validToken is the session token the setup service accepts.
	validToken string
	// signedIn is set when the SRP proof was accepted.
	signedIn bool
	// initA is the client public value of the sign-in in progress.
	initA []byte
}

type fakeMaster struct {
	id       string
	filename string // plain; sent base64
	size     int
	fprint   string
	live     bool
	deleted  bool
}

var (
	srpPrime, _ = new(big.Int).SetString(
		"AC6BDB41324A9A9BF166DE5E1389582FAF72B6651987EE07FC3192943DB56050"+
			"A37329CBB4A099ED8193E0757767A13DD52312AB4B03310DCD7F48A9DA04FD50"+
			"E8083969EDB767B0CF6095179A163AB3661A05FBD5FAAAE82918A9962F0B93B8"+
			"55F97993EC975EEAA80D740ADBF4FF747359D041D5C33EA71D281E446B14773B"+
			"CA97B43A23FB801676BD207A436C6481F1D2B9078717461A5B9D32E688F87748"+
			"544523B524B0D57D5EA77A2775D2ECFA032CFBDBF52FB3786160279004E57AE6"+
			"AF874E7303CE53299CCC041C7BC308D82A5698F3A8D0C38271AE35F8E9DBFBB6"+
			"94B5C803D89F7AE435DE236D525F54759B65E372FCD68EF20FA7111F9E4AFF73", 16)
	srpGen = big.NewInt(2)
)

func h(parts ...[]byte) []byte {
	s := sha256.New()
	for _, p := range parts {
		s.Write(p)
	}
	return s.Sum(nil)
}

func pad(b []byte) []byte {
	n := len(srpPrime.Bytes())
	out := make([]byte, n)
	copy(out[n-len(b):], b)
	return out
}

func newFakeApple(t *testing.T) *fakeApple {
	t.Helper()
	a := &fakeApple{t: t, password: "pw", code: "123456", validToken: "token-1"}
	a.salt = []byte("0123456789abcdef")
	// protocol s2k_fo with 1000 iterations: x from the password the textbook way.
	pass := sha256.Sum256([]byte(a.password))
	derived := pbkdf2sha256([]byte(fmt.Sprintf("%x", pass[:])), a.salt, 1000)
	inner := h([]byte(":"), derived)
	x := new(big.Int).SetBytes(h(a.salt, inner))
	a.verify = new(big.Int).Exp(srpGen, x, srpPrime)
	a.b = big.NewInt(0).SetBytes([]byte("a-fixed-private-value-for-the-server-side-of-the-test!"))
	k := new(big.Int).SetBytes(h(srpPrime.Bytes(), pad(srpGen.Bytes())))
	a.pubB = new(big.Int).Add(new(big.Int).Mul(k, a.verify), new(big.Int).Exp(srpGen, a.b, srpPrime))
	a.pubB.Mod(a.pubB, srpPrime)
	a.srv = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.srv.Close)
	return a
}

// pbkdf2sha256 is PBKDF2-HMAC-SHA256 with one 32-byte block, so the test needs
// nothing of the client's.
func pbkdf2sha256(password, salt []byte, iterations int) []byte {
	mac := func(data []byte) []byte {
		key := password
		if len(key) > 64 {
			key = h(key)
		}
		ipad, opad := make([]byte, 64), make([]byte, 64)
		for i := range ipad {
			var kb byte
			if i < len(key) {
				kb = key[i]
			}
			ipad[i], opad[i] = kb^0x36, kb^0x5c
		}
		return h(opad, h(ipad, data))
	}
	u := mac(append(append([]byte{}, salt...), 0, 0, 0, 1))
	out := append([]byte{}, u...)
	for i := 1; i < iterations; i++ {
		u = mac(u)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

func (a *fakeApple) endpoints(string) ops.ICloudEndpoints {
	return ops.ICloudEndpoints{
		Setup: a.srv.URL + "/setup/ws/1", Home: a.srv.URL, AuthRoot: a.srv.URL, Auth: a.srv.URL + "/appleauth/auth",
	}
}

func (a *fakeApple) provider(clk clock.Clock) ops.ICloud {
	return ops.ICloud{StateDir: a.t.TempDir(), Clock: clk, Endpoints: a.endpoints}
}

func (a *fakeApple) account(w http.ResponseWriter) {
	hsa := 0
	if a.twoFactor {
		hsa = 2
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dsInfo":               map[string]any{"hsaVersion": hsa},
		"hsaTrustedBrowser":    !a.twoFactor || a.trusted,
		"hsaChallengeRequired": false,
		"webservices":          map[string]any{"ckdatabasews": map[string]any{"url": a.srv.URL + "/ck", "status": "active"}},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *fakeApple) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	a.calls = append(a.calls, r.Method+" "+r.URL.Path)
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && path == "/appleauth/auth/signin/init":
		if r.Header.Get("Origin") != a.srv.URL || r.Header.Get("X-Apple-Widget-Key") == "" || in["accountName"] != "me@example.com" {
			http.Error(w, "bad init", http.StatusBadRequest)
			return
		}
		a.initA, _ = base64.StdEncoding.DecodeString(in["a"].(string))
		writeJSON(w, http.StatusOK, map[string]any{
			"salt": base64.StdEncoding.EncodeToString(a.salt), "b": base64.StdEncoding.EncodeToString(a.pubB.Bytes()),
			"c": "challenge-c", "iteration": 1000, "protocol": "s2k_fo",
		})
	case r.Method == http.MethodPost && path == "/appleauth/auth/signin/complete":
		a.complete(w, r, in)
	case r.Method == http.MethodPost && path == "/setup/ws/1/accountLogin":
		if in["dsWebAuthToken"] != a.validToken || in["extended_login"] != true {
			writeJSON(w, http.StatusMisdirectedRequest, map[string]any{"error": "Missing X-APPLE-WEBAUTH-TOKEN cookie"})
			return
		}
		a.account(w)
	case r.Method == http.MethodPost && path == "/setup/ws/1/validate":
		if c, err := r.Cookie("X-APPLE-WEBAUTH-USER"); err != nil || c.Value != "ok" {
			writeJSON(w, http.StatusMisdirectedRequest, map[string]any{"error": "Invalid session"})
			return
		}
		a.account(w)
	case r.Method == http.MethodGet && path == "/appleauth/auth":
		writeJSON(w, http.StatusOK, map[string]any{"trustedPhoneNumbers": []any{
			map[string]any{"id": 7, "numberWithDialCode": "+•• •••• ••12", "pushMode": "sms"},
			map[string]any{"id": 8, "numberWithDialCode": "+•• •••• ••34", "pushMode": "voice"},
		}})
	case r.Method == http.MethodPut && path == "/appleauth/auth/verify/phone":
		if in["mode"] != "sms" || in["phoneNumber"].(map[string]any)["id"] != float64(7) {
			http.Error(w, "bad phone", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && path == "/appleauth/auth/verify/phone/securitycode":
		if in["securityCode"].(map[string]any)["code"] != a.code {
			writeJSON(w, http.StatusBadRequest, map[string]any{"service_errors": []any{map[string]any{"code": "-21669", "title": "Incorrect verification code.", "message": "Please try again."}}, "hasError": true})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && path == "/appleauth/auth/2sv/trust":
		a.trusted = true
		w.Header().Set("X-Apple-Session-Token", a.validToken)
		w.Header().Set("X-Apple-TwoSV-Trust-Token", "trust-1")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/ck/database/1/com.apple.photos.cloud/production/private/records/query"):
		a.records(w, in)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/dl/"):
		name := strings.TrimPrefix(path, "/dl/")
		_, _ = w.Write([]byte("bytes-of-" + name))
	default:
		http.NotFound(w, r)
	}
}

func (a *fakeApple) complete(w http.ResponseWriter, _ *http.Request, in map[string]any) {
	m1, _ := base64.StdEncoding.DecodeString(in["m1"].(string))
	m2, _ := base64.StdEncoding.DecodeString(in["m2"].(string))
	pubA := new(big.Int).SetBytes(a.initA)
	u := new(big.Int).SetBytes(h(pad(pubA.Bytes()), pad(a.pubB.Bytes())))
	// S = (A * v^u)^b
	s := new(big.Int).Exp(new(big.Int).Mul(pubA, new(big.Int).Exp(a.verify, u, srpPrime)), a.b, srpPrime)
	key := h(s.Bytes())
	hN, hG := h(srpPrime.Bytes()), h(pad(srpGen.Bytes()))
	x := make([]byte, 32)
	for i := range x {
		x[i] = hN[i] ^ hG[i]
	}
	want := h(x, h([]byte("me@example.com")), a.salt, pubA.Bytes(), a.pubB.Bytes(), key)
	if string(m1) != string(want) || string(m2) != string(h(pubA.Bytes(), m1, key)) || in["c"] != "challenge-c" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"serviceErrors": "bad proof"})
		return
	}
	a.signedIn = true
	http.SetCookie(w, &http.Cookie{Name: "X-APPLE-WEBAUTH-USER", Value: "ok", Path: "/"})
	w.Header().Set("X-Apple-Session-Token", a.validToken)
	w.Header().Set("X-Apple-ID-Session-Id", "sess-1")
	w.Header().Set("X-Apple-ID-Account-Country", "USA")
	w.Header().Set("scnt", "scnt-1")
	w.WriteHeader(http.StatusOK)
}

func (a *fakeApple) records(w http.ResponseWriter, in map[string]any) {
	query, _ := in["query"].(map[string]any)
	if query["recordType"] == "CheckIndexingState" {
		writeJSON(w, http.StatusOK, map[string]any{"records": []any{map[string]any{"fields": map[string]any{"state": map[string]any{"value": "FINISHED"}}}}})
		return
	}
	if query["recordType"] != "CPLAssetAndMasterByAddedDate" && query["recordType"] != "CPLAssetAndMasterInSmartAlbumByAssetDate" {
		writeJSON(w, http.StatusOK, map[string]any{"errors": []any{map[string]any{"errorCode": "BAD_REQUEST"}}})
		return
	}
	var start, limit int
	for _, f := range query["filterBy"].([]any) {
		f := f.(map[string]any)
		if f["fieldName"] == "startRank" {
			start = int(f["fieldValue"].(map[string]any)["value"].(float64))
		}
	}
	limit = int(in["resultsLimit"].(float64))
	var records []any
	for i := start; i < len(a.photos) && i < start+limit; i++ {
		p := a.photos[i]
		fields := map[string]any{
			"filenameEnc":            map[string]any{"value": base64.StdEncoding.EncodeToString([]byte(p.filename)), "type": "ENCRYPTED_BYTES"},
			"resOriginalRes":         map[string]any{"value": map[string]any{"size": p.size, "downloadURL": a.srv.URL + "/dl/" + p.id}},
			"resOriginalFingerprint": map[string]any{"value": p.fprint},
			"resOriginalFileType":    map[string]any{"value": "public.jpeg"},
		}
		if p.live {
			fields["resOriginalVidComplRes"] = map[string]any{"value": map[string]any{"size": 4, "downloadURL": a.srv.URL + "/dl/" + p.id + "-video"}}
			fields["resOriginalVidComplFingerprint"] = map[string]any{"value": p.fprint + "-v"}
			fields["resOriginalVidComplFileType"] = map[string]any{"value": "com.apple.quicktime-movie"}
		}
		records = append(records,
			map[string]any{"recordName": "asset-" + p.id, "recordType": "CPLAsset", "fields": map[string]any{"masterRef": map[string]any{"value": map[string]any{"recordName": p.id}}}},
			map[string]any{"recordName": p.id, "recordType": "CPLMaster", "fields": fields, "created": map[string]any{"timestamp": 1700000000000 + i}, "deleted": p.deleted},
		)
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

func (a *fakeApple) did(call string) bool {
	for _, c := range a.calls {
		if c == call {
			return true
		}
	}
	return false
}

func signInInput(dir string) ops.AuthInput {
	return ops.AuthInput{
		Credential: id.Nth(1), Inputs: map[string]string{"username": "me@example.com", "password": "pw", "domain": "com"},
		ArtifactDir: dir, Identity: ops.Identity{Public: map[string]string{"domain": "com"}},
	}
}

func TestICloudSignInAndImport(t *testing.T) {
	apple := newFakeApple(t)
	clk := clock.NewFake(epoch)
	dl := wait.Quiesce.Start(clk)
	p := apple.provider(clk)
	dir := filepath.Join(t.TempDir(), "session")

	res, err := p.Authenticate(dl, signInInput(dir))
	if err != nil {
		t.Fatal(err)
	}
	if res.AuthStatus != ops.AuthConnected || res.Status != cloud.CredConnected || res.ArtifactDir != dir || res.Public["domain"] != "com" || res.Pending != nil {
		t.Fatalf("result = %+v", res)
	}
	if !apple.signedIn {
		t.Fatal("the server never accepted the SRP proof")
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("session dir = %v %v", fi, err)
	}
	var session map[string]string
	bs, err := os.ReadFile(filepath.Join(dir, "session_data.json"))
	if err != nil || json.Unmarshal(bs, &session) != nil || session["session_token"] != "token-1" || session["scnt"] != "scnt-1" || session["session_id"] != "sess-1" || session["account_country"] != "USA" {
		t.Errorf("session_data.json = %s %v", bs, err)
	}
	if cid, err := os.ReadFile(filepath.Join(dir, "client_id.txt")); err != nil || !strings.HasPrefix(string(cid), "auth-") {
		t.Errorf("client_id.txt = %q %v", cid, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); err != nil {
		t.Errorf("cookie jar: %v", err)
	}

	// 201 photos, the 5th a live photo, the 6th gone; a name with characters a path does not keep.
	for i := 0; i < 201; i++ {
		m := fakeMaster{id: "P" + strconv.Itoa(i), filename: fmt.Sprintf("IMG_%04d.JPG", i), size: 10 + i, fprint: "fp" + strconv.Itoa(i)}
		apple.photos = append(apple.photos, m)
	}
	apple.photos[4].live = true
	apple.photos[5].deleted = true
	apple.photos[6].filename = "my photo (1)#a.b.jpg"

	im, err := p.NewImporter(dl, cloud.Credential{ArtifactDir: dir, PublicConfig: map[string]string{"domain": "com"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := im.ForceAuth(dl); err != nil {
		t.Fatalf("force auth: %v", err)
	}
	if !apple.did("POST /setup/ws/1/validate") {
		t.Error("the stored session was not validated")
	}
	first, err := im.List(dl, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 200 masters, one of them live: 201 files.
	if len(first.Files) != 201 || !first.HasMore || first.Cursor != "200" {
		t.Fatalf("first page = %d files more=%v cursor=%q", len(first.Files), first.HasMore, first.Cursor)
	}
	if f := first.Files[4]; f.Key != "P4" || f.Filename != "IMG_0004.JPG" || f.Size != 14 || f.ETag != "fp4" || f.MIME != "public.jpeg" || f.Deleted {
		t.Errorf("file 4 = %+v", f)
	}
	if f := first.Files[5]; f.Key != "P4:live" || f.Filename != "IMG_0004.MOV" || f.Size != 4 || f.ETag != "fp4-v" || f.MIME != "com.apple.quicktime-movie" {
		t.Errorf("live = %+v", f)
	}
	if f := first.Files[6]; f.Key != "P5" || !f.Deleted {
		t.Errorf("deleted = %+v", f)
	}
	if f := first.Files[7]; f.Key != "P6" || f.Filename != "my_photo__1__a_b.jpg" {
		t.Errorf("cleaned name = %+v", f)
	}
	if f := first.Files[0]; f.ModifiedAt.UnixMilli() != 1700000000000 {
		t.Errorf("added = %v", f.ModifiedAt)
	}
	second, err := im.List(dl, first.Cursor, nil)
	if err != nil || len(second.Files) != 1 || second.HasMore || second.Cursor != "" || second.Files[0].Key != "P200" {
		t.Fatalf("second page = %+v %v", second, err)
	}
	// An album that does not exist is refused; a smart album is a different query.
	if _, err := im.List(dl, "", map[string]string{"album": "Nope"}); err == nil || !strings.Contains(err.Error(), `get remote album "Nope": album Nope not found`) {
		t.Errorf("unknown album = %v", err)
	}
	if page, err := im.List(dl, "", map[string]string{"album": " Favorites "}); err != nil || len(page.Files) == 0 {
		t.Errorf("favorites = %v %v", page, err)
	}

	var sb strings.Builder
	if n, err := im.Download(dl, "P3", &sb); err != nil || n != int64(len("bytes-of-P3")) || sb.String() != "bytes-of-P3" {
		t.Errorf("download = %d %q %v", n, sb.String(), err)
	}
	sb.Reset()
	if _, err := im.Download(dl, "P4:live", &sb); err != nil || sb.String() != "bytes-of-P4-video" {
		t.Errorf("live download = %q %v", sb.String(), err)
	}
	// A photo this importer never listed is found by walking All Photos.
	fresh, _ := p.NewImporter(dl, cloud.Credential{ArtifactDir: dir})
	sb.Reset()
	if _, err := fresh.Download(dl, "P200", &sb); err != nil || sb.String() != "bytes-of-P200" {
		t.Errorf("walked download = %q %v", sb.String(), err)
	}
	if _, err := fresh.Download(dl, "P999", &sb); err == nil || !strings.Contains(err.Error(), "photo P999 not found in iCloud") {
		t.Errorf("missing photo = %v", err)
	}
}

// A session Apple no longer accepts, or none, is an error of ForceAuth: the
// importer holds no password to sign in again with.
func TestICloudStoredSessionIsRefused(t *testing.T) {
	apple := newFakeApple(t)
	clk := clock.NewFake(epoch)
	dl := wait.Quiesce.Start(clk)
	p := apple.provider(clk)
	empty := t.TempDir()
	im, _ := p.NewImporter(dl, cloud.Credential{ArtifactDir: empty})
	if err := im.ForceAuth(dl); err == nil {
		t.Error("an empty session directory was accepted")
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "session_data.json"), []byte(`{"session_token":"stale"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	im, _ = p.NewImporter(dl, cloud.Credential{ArtifactDir: other})
	if err := im.ForceAuth(dl); err == nil || !strings.Contains(err.Error(), "validateToken failed") {
		t.Errorf("stale session = %v", err)
	}
}

// A wrong password is Apple's refusal, which is the sign-in's error.
func TestICloudWrongPassword(t *testing.T) {
	apple := newFakeApple(t)
	clk := clock.NewFake(epoch)
	in := signInInput(filepath.Join(t.TempDir(), "s"))
	in.Inputs["password"] = "wrong"
	_, err := apple.provider(clk).Authenticate(wait.Quiesce.Start(clk), in)
	if err == nil || !strings.Contains(err.Error(), "icloud authentication failed: signin failed: SRP signin complete failed") {
		t.Errorf("err = %v", err)
	}
}

// An account with two-factor authentication is sent an SMS code to its first
// trusted phone and answers pending_challenge; the code trusts the session; a
// wrong code is Apple's -21669 and leaves the sign-in pending.
func TestICloudSMSChallenge(t *testing.T) {
	apple := newFakeApple(t)
	apple.twoFactor = true
	clk := clock.NewFake(epoch)
	dl := wait.Quiesce.Start(clk)
	p := apple.provider(clk)
	dir := filepath.Join(t.TempDir(), "session")
	res, err := p.Authenticate(dl, signInInput(dir))
	if err != nil {
		t.Fatal(err)
	}
	c := res.Challenge
	if res.AuthStatus != ops.AuthChallengeRequired || res.Status != cloud.CredPendingChallenge || res.Pending == nil || c == nil ||
		c.Type != "verification_code" || c.Title != "cloudProvider.icloud.challenge.sms.title" || c.Params["phone"] != "+•• •••• ••12" ||
		len(c.Fields) != 1 || c.Fields[0].Name != "code" {
		t.Fatalf("result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "session_data.json")); err == nil {
		t.Error("a session that still needs a code was persisted")
	}
	cred := cloud.Credential{ArtifactDir: dir, PublicConfig: map[string]string{"domain": "com"}}
	if _, err := p.VerifyChallenge(dl, ops.ChallengeInput{Credential: cred, Pending: res.Pending, Inputs: map[string]string{"code": " "}}); err == nil || err.Error() != "verification code is required" {
		t.Errorf("no code = %v", err)
	}
	if _, err := p.VerifyChallenge(dl, ops.ChallengeInput{Credential: cred, Pending: res.Pending, Inputs: map[string]string{"code": "000000"}}); err == nil || !strings.Contains(err.Error(), "icloud SMS verification failed") {
		t.Errorf("wrong code = %v", err)
	}
	done, err := p.VerifyChallenge(dl, ops.ChallengeInput{Credential: cred, Pending: res.Pending, Inputs: map[string]string{"code": "123456"}})
	if err != nil || done.AuthStatus != ops.AuthConnected || done.Status != cloud.CredConnected || done.ArtifactDir != dir || done.Public["domain"] != "com" {
		t.Fatalf("done = %+v %v", done, err)
	}
	if !apple.did("GET /appleauth/auth/2sv/trust") {
		t.Error("the session was not trusted")
	}
	bs, _ := os.ReadFile(filepath.Join(dir, "session_data.json"))
	var session map[string]string
	if json.Unmarshal(bs, &session) != nil || session["trust_token"] != "trust-1" {
		t.Errorf("session_data.json = %s", bs)
	}
}

// A request is bounded by what is left of its deadline.
func TestICloudRequestsHonourTheDeadline(t *testing.T) {
	apple := newFakeApple(t)
	clk := clock.NewFake(epoch)
	dl := wait.Quiesce.Start(clk)
	clk.Advance(16 * 60 * 1e9)
	if _, err := apple.provider(clk).Authenticate(dl, signInInput(filepath.Join(t.TempDir(), "s"))); err == nil || !strings.Contains(err.Error(), wait.ErrTimeout.Error()) {
		t.Errorf("err = %v", err)
	}
	if len(apple.calls) != 0 {
		t.Errorf("calls = %v", apple.calls)
	}
}
