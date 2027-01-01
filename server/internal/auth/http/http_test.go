package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// both is what the fake stands in for: the reads and the writes.
type both interface {
	Reads
	Writes
}

// fakeAPI scripts what the operations answer and records what a route asked.
// Every method it does not define is the embedded nil interface's, which
// panics: a route may call only what its test scripted.
type fakeAPI struct {
	both
	limiter *ops.RateLimiter
	// registers counts the registrations that reached the operation.
	registers int

	session  *ops.Session
	err      error
	logoutOf []string
	replaced [][2]string
	discards []string
	edit     ops.UserEdit
}

func (f *fakeAPI) Limiter() *ops.RateLimiter { return f.limiter }
func (f *fakeAPI) Now() time.Time            { return now }
func (f *fakeAPI) RefreshTokenTTL() time.Duration {
	return time.Hour
}
func (f *fakeAPI) CSRFToken(refresh string) string { return "v1.proof-" + refresh }
func (f *fakeAPI) ValidCSRFToken(refresh, csrf string) bool {
	return csrf == "v1.proof-"+refresh
}
func (f *fakeAPI) Login(wait.Deadline, string, string) (*ops.Session, error) { return f.session, f.err }
func (f *fakeAPI) Register(wait.Deadline, string, string) (*ops.Session, error) {
	f.registers++
	return f.session, f.err
}
func (f *fakeAPI) Refresh(wait.Deadline, string) (*ops.Session, error) { return f.session, f.err }
func (f *fakeAPI) Logout(token string) error {
	f.logoutOf = append(f.logoutOf, token)
	return f.err
}
func (f *fakeAPI) Replace(previous, issued string) error {
	f.replaced = append(f.replaced, [2]string{previous, issued})
	return nil
}
func (f *fakeAPI) Discard(issued string) error {
	f.discards = append(f.discards, issued)
	return nil
}
func (f *fakeAPI) DeletePasskey(wait.Deadline, auth.UserID, int64, string) (ops.StatusResult, error) {
	return ops.StatusResult{}, f.err
}
func (f *fakeAPI) AdminUpdateUser(_ wait.Deadline, _, _ auth.UserID, e ops.UserEdit) (compose.View, error) {
	f.edit = e
	return compose.View{}, f.err
}
func (f *fakeAPI) BeginPasskeyLogin(wait.Deadline, string, string) (ops.PasskeyOptions, error) {
	return ops.PasskeyOptions{}, f.err
}
func (f *fakeAPI) ChangePassword(wait.Deadline, auth.UserID, string, string) error { return f.err }

func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

const admin, alice = owner.UserID(1), owner.UserID(2)

// ipAttempts is the limiter's budget of one client address.
const ipAttempts = 100

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	l, err := ops.NewRateLimiter(config.AuthRateLimitConfig{IPAttempts: ipAttempts, SubjectAttempts: 2, Window: time.Minute, Lockout: 5 * time.Minute, MaxEntries: 10}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	api.limiter = l
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api, api) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				o := httpapi.Origin{ClientIP: netip.MustParseAddr("192.0.2.1"), TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}
				if len(f.Origin) > 0 {
					o.BrowserOrigin = f.Origin[0]
				}
				o.IsSecureForPasskey = strings.HasPrefix(o.BrowserOrigin, "https://")
				return o, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(now), IDs: &id.Sequence{}, Reader: nil,
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Cookie" {
			r.AddCookie(&nethttp.Cookie{Name: refreshCookieName, Value: headers[i+1]})
			continue
		}
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func problemType(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Type   string `json:"type"`
		Status int    `json:"status"`
		Retry  int64  `json:"retry_after_seconds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a problem: %q", rec.Body.String())
	}
	if p.Status != rec.Code {
		t.Fatalf("problem status %d, response %d", p.Status, rec.Code)
	}
	return p.Type
}

const (
	typeInvalidCredentials = "https://lumilio.org/problems/auth/invalid-credentials"
	typeSessionExpired     = "https://lumilio.org/problems/auth/session-expired"
	typeRateLimited        = "https://lumilio.org/problems/auth/rate-limited"
	typePasskeyUnavailable = "https://lumilio.org/problems/auth/passkey-unavailable"
	typeAbout              = "about:blank"
)

func cookies(rec *httptest.ResponseRecorder) []*nethttp.Cookie { return rec.Result().Cookies() }

func issued(token string) *ops.Session {
	return &ops.Session{AccessToken: "jwt", ExpiresAt: now.Add(15 * time.Minute), RefreshToken: token, User: &compose.View{User: auth.User{ID: 2, Username: "alice", Role: auth.RoleUser}}}
}

func TestRefreshInstallsTheSessionCookie(t *testing.T) {
	api := &fakeAPI{session: issued("new-token")}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/auth/refresh", "", "", "Cookie", "old-token", "X-CSRF-Token", "v1.proof-old-token", "Origin", "http://example.com")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	cs := cookies(rec)
	if len(cs) != 1 {
		t.Fatalf("cookies = %v", cs)
	}
	c := cs[0]
	if c.Name != "lumilio_refresh" || c.Value != "new-token" || c.Path != "/api/v1/auth" || c.MaxAge != 3600 || !c.HttpOnly || c.Secure || c.SameSite != nethttp.SameSiteLaxMode || !c.Expires.Equal(now.Add(time.Hour)) {
		t.Fatalf("cookie = %+v", c)
	}
	var body AuthResponseDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.CSRFToken != "v1.proof-new-token" || body.AccessToken != "jwt" || body.User == nil || body.User.Role != "user" || body.RequiresMFA {
		t.Fatalf("body = %+v, %v", body, err)
	}
	// The rotation revoked the old cookie already.
	if len(api.replaced) != 1 || api.replaced[0] != [2]string{"", "new-token"} {
		t.Fatalf("replaced = %v", api.replaced)
	}
}

// Only the 503 says that the cookie can be presented again.
func TestRefreshSaysWhetherTheCookieIsStillGood(t *testing.T) {
	for err, status := range map[error]int{wait.ErrTimeout: 503, errors.New("read failed"): 500} {
		h := newHandler(t, &fakeAPI{err: err})
		rec := do(h, "POST", "/api/v1/auth/refresh", "", "", "Cookie", "tok", "X-CSRF-Token", "v1.proof-tok")
		if rec.Code != status || len(cookies(rec)) != 0 {
			t.Fatalf("%v: %d %s %v", err, rec.Code, rec.Body, cookies(rec))
		}
	}
}

func TestRefreshRefusals(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for name, c := range map[string]struct {
		headers []string
		status  int
		typ     string
	}{
		"no cookie":    {nil, 401, typeSessionExpired},
		"blank cookie": {[]string{"Cookie", "  "}, 401, typeSessionExpired},
		"no proof":     {[]string{"Cookie", "tok"}, 403, typeAbout},
		"foreign":      {[]string{"Cookie", "tok", "X-CSRF-Token", "v1.proof-other"}, 403, typeAbout},
	} {
		rec := do(h, "POST", "/api/v1/auth/refresh", "", "", c.headers...)
		if rec.Code != c.status || problemType(t, rec) != c.typ {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if len(cookies(rec)) != 0 {
			t.Fatalf("%s: a refusal of the request cleared the cookie", name)
		}
	}
	// A credential the store refused, a deactivated user's included, answers
	// session-expired and clears the cookie.
	for i, err := range []error{auth.ErrTokenNotFound, auth.ErrInvalidToken, auth.ErrExpiredToken, auth.ErrPasswordChangeRequired, auth.ErrUserNotFound} {
		api.err = err
		tok := "tok" + string(rune('a'+i))
		rec := do(h, "POST", "/api/v1/auth/refresh", "", "", "Cookie", tok, "X-CSRF-Token", "v1.proof-"+tok)
		cs := cookies(rec)
		if rec.Code != 401 || problemType(t, rec) != typeSessionExpired || len(cs) != 1 || cs[0].MaxAge >= 0 || cs[0].Value != "" {
			t.Fatalf("%v: %d %s %v", err, rec.Code, rec.Body, cs)
		}
	}
}

func TestRefreshLocksOutAStaleCredential(t *testing.T) {
	api := &fakeAPI{err: auth.ErrTokenNotFound}
	h := newHandler(t, api)
	valid := []string{"Cookie", "stale", "X-CSRF-Token", "v1.proof-stale"}
	for i := 1; i <= 2; i++ {
		if rec := do(h, "POST", "/api/v1/auth/refresh", "", "", valid...); rec.Code != 401 {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	rec := do(h, "POST", "/api/v1/auth/refresh", "", "", valid...)
	if rec.Code != 429 || problemType(t, rec) != typeRateLimited || rec.Header().Get("Retry-After") != "300" {
		t.Fatalf("locked: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"retry_after_seconds":300`) {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestRegistrationIsClosedAndLimited(t *testing.T) {
	api := &fakeAPI{err: auth.ErrRegistrationClosed}
	h := newHandler(t, api)
	const body = `{"username":"mallory","password":"Correct-Horse-7"}`
	for i := 1; i <= ipAttempts; i++ {
		if rec := do(h, "POST", "/api/v1/auth/register/start", "", body); rec.Code != 403 || problemType(t, rec) != typeAbout || len(cookies(rec)) != 0 {
			t.Fatalf("attempt %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := do(h, "POST", "/api/v1/auth/register/start", "", body)
	if rec.Code != 429 || problemType(t, rec) != typeRateLimited || rec.Header().Get("Retry-After") != "300" {
		t.Fatalf("locked: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if api.registers != ipAttempts {
		t.Errorf("%d registrations reached the operation, want %d", api.registers, ipAttempts)
	}
}

func TestSessionOnAPlainHTTPCrossSiteOriginIsDiscarded(t *testing.T) {
	api := &fakeAPI{session: issued("fresh")}
	h := newHandler(t, api)
	// The browser's origin is another site than the plain-http target.
	rec := do(h, "POST", "/api/v1/auth/login", "", `{"username":"alice","password":"x"}`, "Origin", "http://other.example")
	if rec.Code != 400 || problemType(t, rec) != typeAbout {
		t.Fatalf("cross-site: %d %s", rec.Code, rec.Body)
	}
	if len(api.discards) != 1 || api.discards[0] != "fresh" || len(cookies(rec)) != 0 {
		t.Fatalf("discards = %v, cookies %v", api.discards, cookies(rec))
	}
}

func TestLogout(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/auth/logout", "", "")
	cs := cookies(rec)
	if rec.Code != 200 || len(cs) != 1 || cs[0].MaxAge >= 0 || !strings.Contains(rec.Body.String(), "Logout successful") || len(api.logoutOf) != 0 {
		t.Fatalf("no session: %d %s %v", rec.Code, rec.Body, cs)
	}
	rec = do(h, "POST", "/api/v1/auth/logout", "", "", "Cookie", "tok", "X-CSRF-Token", "v1.proof-wrong")
	if rec.Code != 403 || len(api.logoutOf) != 0 {
		t.Fatalf("bad proof: %d, revoked %v", rec.Code, api.logoutOf)
	}
	rec = do(h, "POST", "/api/v1/auth/logout", "", "", "Cookie", "tok", "X-CSRF-Token", "v1.proof-tok")
	cs = cookies(rec)
	if rec.Code != 200 || len(api.logoutOf) != 1 || api.logoutOf[0] != "tok" || len(cs) != 1 || cs[0].MaxAge >= 0 {
		t.Fatalf("logout: %d %v %v", rec.Code, api.logoutOf, cs)
	}
}

func TestLoginRefusalsAndTheLimit(t *testing.T) {
	api := &fakeAPI{err: auth.ErrInvalidPassword}
	h := newHandler(t, api)
	body := `{"username":"Alice","password":"bad"}`
	for i := 1; i <= 2; i++ {
		rec := do(h, "POST", "/api/v1/auth/login", "", body)
		if rec.Code != 401 || problemType(t, rec) != typeInvalidCredentials {
			t.Fatalf("attempt %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	// The same subject under another spelling is the same subject.
	if rec := do(h, "POST", "/api/v1/auth/login", "", `{"username":" alice ","password":"bad"}`); rec.Code != 429 {
		t.Fatalf("third attempt: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/v1/auth/login", "", `{"username":"bob","password":"bad"}`); rec.Code != 401 {
		t.Fatalf("other subject: %d", rec.Code)
	}
	// A success forgets the failures.
	api.err, api.session = nil, issued("t")
	if rec := do(h, "POST", "/api/v1/auth/login", "", `{"username":"carol","password":"good"}`); rec.Code != 200 {
		t.Fatalf("carol: %d %s", rec.Code, rec.Body)
	}
	api.err, api.session = auth.ErrInvalidPassword, nil
	for i := 1; i <= 2; i++ {
		if rec := do(h, "POST", "/api/v1/auth/login", "", `{"username":"carol","password":"bad"}`); rec.Code != 401 {
			t.Fatalf("carol after success %d: %d", i, rec.Code)
		}
	}
	// An unreadable body, an empty password and a missing name never reach the operation.
	for _, b := range []string{`x`, `{"username":"a","password":""}`, `{"password":"x"}`} {
		if rec := do(h, "POST", "/api/v1/auth/login", "", b); rec.Code != 400 {
			t.Fatalf("%s: %d", b, rec.Code)
		}
	}
}

func TestPasskeyCeremoniesNeedASecureOrigin(t *testing.T) {
	api := &fakeAPI{err: auth.ErrPasskeyNotConfigured}
	h := newHandler(t, api)
	cred := `{"challenge_token":"x","credential":{"id":"AAAA"}}`
	for name, c := range map[string]struct{ path, as, body string }{
		"enrol options": {"/api/v1/auth/mfa/passkeys/options", "alice", ""},
		"enrol verify":  {"/api/v1/auth/mfa/passkeys/verify", "alice", `{"challenge_token":"x","credential":{"id":"AAAA"},"security_token":"x"}`},
		"login options": {"/api/v1/auth/passkeys/login/options", "", `{"username":"alice"}`},
		"login verify":  {"/api/v1/auth/passkeys/login/verify", "", cred},
	} {
		rec := do(h, "POST", c.path, c.as, c.body)
		if rec.Code != 400 || problemType(t, rec) != typePasskeyUnavailable {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// An anonymous caller of a signed-in route is refused before the origin is asked.
	if rec := do(h, "POST", "/api/v1/auth/mfa/passkeys/options", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	// On a secure origin a missing credential and an empty username are 400s of their own.
	https := []string{"Origin", "https://photos.example.com"}
	if rec := do(h, "POST", "/api/v1/auth/passkeys/login/verify", "", `{"challenge_token":"x"}`, https...); rec.Code != 400 || problemType(t, rec) != typeAbout {
		t.Fatalf("no credential: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/v1/auth/passkeys/login/options", "", `{}`, https...); rec.Code != 400 || problemType(t, rec) != typeAbout {
		t.Fatalf("no username: %d %s", rec.Code, rec.Body)
	}
	// A user without passkeys is refused like an unknown one, and then limited.
	for i := 0; i < 2; i++ {
		rec := do(h, "POST", "/api/v1/auth/passkeys/login/options", "", `{"username":"alice"}`, https...)
		if rec.Code != 401 || problemType(t, rec) != typeInvalidCredentials {
			t.Fatalf("login options %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "POST", "/api/v1/auth/passkeys/login/options", "", `{"username":"alice"}`, https...); rec.Code != 429 {
		t.Fatalf("locked: %d", rec.Code)
	}
}

func TestDeletePasskeyRefusals(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for err, want := range map[error]int{
		auth.ErrPasskeyCredentialNotFound: 404, auth.ErrInvalidSecurityProof: 401, auth.ErrPasskeyNotConfigured: 404,
	} {
		api.err = err
		rec := do(h, "DELETE", "/api/v1/auth/mfa/passkeys/9", "alice", `{"security_token":"t"}`)
		if rec.Code != want || problemType(t, rec) != typeAbout {
			t.Fatalf("%v: %d %s", err, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "DELETE", "/api/v1/auth/mfa/passkeys/9", "alice", `{}`); rec.Code != 400 {
		t.Fatalf("no proof: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/v1/auth/mfa/passkeys/abc", "alice", `{"security_token":"t"}`); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func TestAdminUpdateRefusals(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for err, c := range map[error]struct {
		status int
		typ    string
	}{
		auth.ErrInvalidUsernameFormat:   {400, typeAbout},
		auth.ErrInvalidDisplayName:      {400, typeAbout},
		auth.ErrCannotDisableLastAdmin:  {400, typeAbout},
		auth.ErrUserNotFound:            {404, typeAbout},
		auth.ErrUserAlreadyExists:       {409, typeAbout},
		auth.ErrInsufficientPermissions: {403, typeAbout},
		compose.ErrAvatarInvalid:        {400, typeAbout},
		compose.ErrAvatarNotPhoto:       {400, typeAbout},
	} {
		api.err = err
		rec := do(h, "PATCH", "/api/v1/users/7", "admin", `{"display_name":"x"}`)
		if rec.Code != c.status || problemType(t, rec) != c.typ {
			t.Fatalf("%v: %d %s", err, rec.Code, rec.Body)
		}
	}
	api.err = nil
	rec := do(h, "PATCH", "/api/v1/users/7", "admin", `{"role":"admin","is_active":false}`)
	if rec.Code != 200 || api.edit.Role == nil || *api.edit.Role != auth.RoleAdmin || api.edit.IsActive == nil || *api.edit.IsActive || api.edit.Username != nil {
		t.Fatalf("edit = %+v (%d)", api.edit, rec.Code)
	}
	if rec := do(h, "PATCH", "/api/v1/users/7", "admin", `{"role":"owner"}`); rec.Code != 400 {
		t.Fatalf("unknown role: %d", rec.Code)
	}
}

// The refusals of a PATCH of the only active admin come from the cell of
// AdminDisableLastActiveAdmin (amendment 510) and answer what the old
// handler answered for each, whatever is_active the PATCH sets
// (legacy api/auth/users.go:200-209); a bad avatar is a 400.
func TestLastAdminRefusalsOnTheWire(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	str := func(s string) *string { return &s }
	only := auth.User{ID: 1, Username: "admin", Role: auth.RoleAdmin, IsActive: true}
	nonAdmin := auth.User{ID: 3, Username: "carol", Role: auth.RoleUser, IsActive: true}
	user, no, yes := auth.RoleUser, false, true
	for _, edit := range []auth.UserEdit{{IsActive: &no}, {IsActive: &yes, Role: &user}, {Role: &user}} {
		base := auth.AdminUpdateFacts{ActorFound: true, Actor: auth.User{ID: 5, Role: auth.RoleAdmin, IsActive: true}, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: edit}
		for _, c := range []struct {
			mod    func(*auth.AdminUpdateFacts)
			status int
		}{
			{func(f *auth.AdminUpdateFacts) { f.ActorFound = false }, 404},
			{func(f *auth.AdminUpdateFacts) { f.Actor = nonAdmin }, 403},
			{func(f *auth.AdminUpdateFacts) { f.Edit.Username = str("a") }, 400},
			{func(f *auth.AdminUpdateFacts) { f.Edit.DisplayName = str("x\ty") }, 400},
			{func(f *auth.AdminUpdateFacts) { f.Edit.AvatarRefusal = compose.ErrAvatarInvalid }, 400},
			{func(f *auth.AdminUpdateFacts) {
				f.Edit.Username = str("dave")
				f.UsernameTaken, f.UsernameTakenBy = true, 9
			}, 409},
			{func(f *auth.AdminUpdateFacts) {}, 400},
		} {
			f := base
			c.mod(&f)
			_, err := auth.DecideAdminUpdate(f)
			if err == nil || !strings.Contains(err.Error(), "AdminDisableLastActiveAdmin") {
				t.Fatalf("%+v: %v is not the cell's", f.Edit, err)
			}
			api.err = err
			rec := do(h, "PATCH", "/api/v1/users/1", "admin", `{"display_name":"x"}`)
			if rec.Code != c.status || problemType(t, rec) != typeAbout {
				t.Errorf("%v: %d %s, want %d", err, rec.Code, rec.Body, c.status)
			}
		}
	}
}

func TestChangePasswordRefusals(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for err, want := range map[error]int{auth.ErrWeakPassword: 400, auth.ErrInvalidCurrentSecret: 401} {
		api.err = err
		if rec := do(h, "PATCH", "/api/v1/users/me/password", "alice", `{"current_password":"a","new_password":"abcdefg"}`); rec.Code != want {
			t.Fatalf("%v: %d", err, rec.Code)
		}
	}
	api.err = nil
	rec := do(h, "PATCH", "/api/v1/users/me/password", "alice", `{"current_password":"a","new_password":"abcdefg"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Password updated successfully") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "PATCH", "/api/v1/users/me/password", "alice", `{"current_password":"a","new_password":"short"}`); rec.Code != 400 {
		t.Fatalf("the contract's own minimum: %d", rec.Code)
	}
}
