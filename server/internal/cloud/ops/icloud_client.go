package ops

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/chyroc/gorequests"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// The web client of iCloud (legacy: server/internal/ingest/cloud/icloud, client.go,
// request.go, error.go, type.go): one signed-in session of an Apple account,
// whose cookies, client id and session tokens live in the credential's session
// directory, so a restart or a later import signs in with the stored session.

// ICloudEndpoints are the base URLs of one iCloud domain (legacy: newClient).
type ICloudEndpoints struct {
	// Setup is the setup web service, Home the web application the headers
	// name as origin, AuthRoot the identity service and Auth its API.
	Setup, Home, AuthRoot, Auth string
}

// appleEndpoints are Apple's own: `cn` is mainland China, anything else `com`.
func appleEndpoints(domain string) ICloudEndpoints {
	if domain == "cn" {
		return ICloudEndpoints{
			Setup: "https://setup.icloud.com.cn/setup/ws/1", Home: "https://www.icloud.com.cn",
			AuthRoot: "https://idmsa.apple.com.cn", Auth: "https://idmsa.apple.com.cn/appleauth/auth",
		}
	}
	return ICloudEndpoints{
		Setup: "https://setup.icloud.com/setup/ws/1", Home: "https://www.icloud.com",
		AuthRoot: "https://idmsa.apple.com", Auth: "https://idmsa.apple.com/appleauth/auth",
	}
}

// The files of a session directory (legacy: client.go).
const (
	icloudCookieFile  = "session.json"
	icloudClientID    = "client_id.txt"
	icloudSessionData = "session_data.json"
)

// icloudSession is what Apple's headers hand the client and a later sign-in
// presents again (legacy: SessionData).
type icloudSession struct {
	SessionToken   string `json:"session_token"`
	Scnt           string `json:"scnt"`
	SessionID      string `json:"session_id"`
	AccountCountry string `json:"account_country"`
	TrustToken     string `json:"trust_token"`
}

// icloudAccount is the part of the account login answer the client reads
// (legacy: ValidateData).
type icloudAccount struct {
	DsInfo *struct {
		HsaVersion int `json:"hsaVersion"`
	} `json:"dsInfo"`
	HsaTrustedBrowser    bool `json:"hsaTrustedBrowser"`
	HsaChallengeRequired bool `json:"hsaChallengeRequired"`
	Webservices          map[string]*struct {
		URL string `json:"url"`
	} `json:"webservices"`
}

// icloudClient is one session (legacy: icloud.Client). It is used by one
// goroutine at a time.
type icloudClient struct {
	appleID  string
	password string
	dir      string
	ep       ICloudEndpoints
	clock    clock.Clock

	clientID string
	session  icloudSession
	data     *icloudAccount
	http     *gorequests.Session
}

// newICloudClient opens the session directory dir (made when it is absent):
// the client id and the session data of an earlier sign-in are read, the
// cookies are the jar `session.json` holds.
func newICloudClient(dir, appleID, password string, ep ICloudEndpoints, clk clock.Clock) (*icloudClient, error) {
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "icloudgo")
	}
	if ok, _ := statefs.Exists(dir); !ok {
		if err := statefs.PrivateDir(dir); err != nil {
			return nil, fmt.Errorf("create cookie dir failed, err: %w", err)
		}
	}
	c := &icloudClient{appleID: appleID, password: password, dir: dir, ep: ep, clock: clk, data: new(icloudAccount)}
	if cached := readSessionFile(filepath.Join(dir, icloudClientID)); len(cached) > 0 {
		c.clientID = string(cached)
	} else {
		id, err := newClientID()
		if err != nil {
			return nil, err
		}
		c.clientID = id
	}
	if cached := readSessionFile(filepath.Join(dir, icloudSessionData)); len(cached) > 0 {
		_ = json.Unmarshal(cached, &c.session)
	}
	c.http = gorequests.NewSession(filepath.Join(dir, icloudCookieFile), gorequests.WithLogger(gorequests.NewDiscardLogger()))
	return c, nil
}

func readSessionFile(path string) []byte {
	bs, _ := os.ReadFile(path)
	return bs
}

// newClientID is "auth-" and a random UUID, the old client's state header.
func newClientID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate client id: %w", err)
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return "auth-" + h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

// flush persists the client id and, once there is one, the session data
// (legacy: Client.flush).
func (c *icloudClient) flush() error {
	if c.clientID != "" {
		if err := statefs.WriteFileAtomic(filepath.Join(c.dir, icloudClientID), []byte(c.clientID)); err != nil {
			return err
		}
	}
	if c.session.SessionToken != "" {
		if bs, _ := json.Marshal(c.session); len(bs) > 0 {
			if err := statefs.WriteFileAtomic(filepath.Join(c.dir, icloudSessionData), bs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *icloudClient) webServiceURL(key string) (string, error) {
	svc, ok := c.data.Webservices[key]
	if !ok || svc == nil {
		return "", fmt.Errorf("webservice not available: %s", key)
	}
	return svc.URL, nil
}

// ---- requests ----

// icloudReq is one request (legacy: rawReq).
type icloudReq struct {
	method  string
	url     string
	headers map[string]string
	query   map[string]string
	body    any
	// expect is the statuses that are the answer; nil accepts any.
	expect []int
	stream bool
	// timeout bounds the whole request, the body of a stream included; 0 is
	// bounded by the deadline only.
	timeout time.Duration
}

func (q *icloudReq) expects(status int) bool {
	if len(q.expect) == 0 {
		return true
	}
	for _, s := range q.expect {
		if s == status {
			return true
		}
	}
	return false
}

func (q *icloudReq) expected() string {
	var s []string
	for _, v := range q.expect {
		s = append(s, fmt.Sprint(v))
	}
	return "[" + strings.Join(s, ",") + "]"
}

// bound is the longest the request may take: the legacy bound of the call,
// cut at what is left of the deadline.
func (c *icloudClient) bound(dl wait.Deadline, legacy time.Duration) (time.Duration, error) {
	if err := dl.Err(); err != nil {
		return 0, err
	}
	if c.clock == nil {
		return legacy, nil
	}
	left := dl.At().Sub(c.clock.Now())
	if left <= 0 {
		return 0, wait.ErrTimeout
	}
	if legacy > 0 && legacy < left {
		return legacy, nil
	}
	return left, nil
}

// do sends a request on net/http with the deadline's context, so a request in
// flight ends when dl does (a run's cancel included): gorequests builds its
// request without a context, so its session supplies only the cookie jar. A
// streamed answer is the open body, which the caller closes; any other is its
// text (legacy: doRequest).
func (c *icloudClient) do(dl wait.Deadline, q *icloudReq) (text string, body io.ReadCloser, status int, err error) {
	limit, err := c.bound(dl, q.timeout)
	if err != nil {
		return "", nil, 0, fmt.Errorf("%s %s failed: %w", q.method, q.url, err)
	}
	jar := c.jar()
	if jar == nil {
		return "", nil, 0, fmt.Errorf("%s %s failed: the session's cookie jar is not available", q.method, q.url)
	}
	ctx, release := dl.Context()
	kept := false
	defer func() {
		if !kept {
			release()
		}
	}()
	req, err := c.build(ctx, q)
	if err != nil {
		return "", nil, 0, fmt.Errorf("%s %s failed: %w", q.method, q.url, err)
	}
	client := &http.Client{Timeout: limit, Jar: jar}
	resp, respErr := client.Do(req)
	if saver, ok := jar.(interface{ Save() error }); ok {
		_ = saver.Save()
	}
	if resp != nil {
		c.remember(resp.Header)
		status = resp.StatusCode
	}
	if resp != nil && status == http.StatusGone {
		_ = resp.Body.Close()
		return "", nil, status, fmt.Errorf("%s %s failed, %w", q.method, q.url, errICloudGone)
	}
	if q.stream {
		if respErr != nil {
			return "", nil, status, fmt.Errorf("%s %s failed, status %d, err: %w", q.method, q.url, status, respErr)
		}
		if !q.expects(status) {
			_ = resp.Body.Close()
			return "", nil, status, fmt.Errorf("%s %s failed, expect status %s, but got %d", q.method, q.url, q.expected(), status)
		}
		kept = true
		return "", &icloudStream{ReadCloser: resp.Body, release: release}, status, nil
	}
	if respErr == nil {
		var raw []byte
		raw, respErr = io.ReadAll(resp.Body)
		text = string(raw)
		_ = resp.Body.Close()
	}
	if respErr != nil {
		return text, nil, status, fmt.Errorf("%s %s failed, status %d, err: %w, response text: %s", q.method, q.url, status, respErr, text)
	}
	if err := serviceError([]byte(text)); err != nil {
		return text, nil, status, fmt.Errorf("%s %s failed, status %d, err: %w", q.method, q.url, status, err)
	}
	if !q.expects(status) {
		return text, nil, status, fmt.Errorf("%s %s failed, expect status %s, but got %d, response text: %s", q.method, q.url, q.expected(), status, text)
	}
	return text, nil, status, nil
}

// jar is the session's persistent cookie jar; nil when it could not be opened.
func (c *icloudClient) jar() http.CookieJar {
	j := c.http.Jar()
	if reflect.ValueOf(j).IsNil() {
		return nil
	}
	return j
}

// build is the request: the query merged into the URL, the headers, the body
// (a string as it is, anything else as JSON) and the cookies of the account's
// domain.
func (c *icloudClient) build(ctx context.Context, q *icloudReq) (*http.Request, error) {
	u, err := url.Parse(q.url)
	if err != nil {
		return nil, err
	}
	if len(q.query) > 0 {
		v := u.Query()
		for k, val := range q.query {
			v.Add(k, val)
		}
		u.RawQuery = v.Encode()
	}
	var body io.Reader
	if q.body != nil {
		// The old client meant to send a text/plain body raw, but its test of the
		// header was spelled differently from the header it set, so every body
		// went out as JSON; a string is sent as it is.
		if text, ok := q.body.(string); ok {
			body = strings.NewReader(text)
		} else {
			raw, err := json.Marshal(q.body)
			if err != nil {
				return nil, err
			}
			body = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequestWithContext(ctx, q.method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gorequests/0.33.0 (https://github.com/chyroc/gorequests)")
	for k, v := range q.headers {
		if strings.EqualFold(k, "user-agent") {
			req.Header.Set(k, v)
		} else {
			req.Header.Add(k, v)
		}
	}
	if q.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if home, err := url.Parse("https://icloud.com.cn"); err == nil {
		var cookies []string
		for _, ck := range c.jar().Cookies(home) {
			cookies = append(cookies, ck.Name+"="+ck.Value)
		}
		if len(cookies) > 0 {
			req.Header.Add("Cookie", strings.Join(cookies, "; "))
		}
	}
	return req, nil
}

// icloudStream is a streamed body that releases its context when closed.
type icloudStream struct {
	io.ReadCloser
	release context.CancelFunc
}

func (b *icloudStream) Close() error {
	b.release()
	return b.ReadCloser.Close()
}

func (c *icloudClient) request(dl wait.Deadline, q *icloudReq) (string, error) {
	text, _, _, err := c.do(dl, q)
	return text, err
}

func (c *icloudClient) requestWithStatus(dl wait.Deadline, q *icloudReq) (string, int, error) {
	text, _, status, err := c.do(dl, q)
	return text, status, err
}

func (c *icloudClient) requestStream(dl wait.Deadline, q *icloudReq) (io.ReadCloser, error) {
	q.stream = true
	_, body, _, err := c.do(dl, q)
	return body, err
}

// remember keeps what Apple's headers say of the session (legacy:
// contextHeader).
func (c *icloudClient) remember(h http.Header) {
	if v := h.Get("X-Apple-ID-Account-Country"); v != "" {
		c.session.AccountCountry = v
	}
	if v := h.Get("X-Apple-ID-Session-Id"); v != "" {
		c.session.SessionID = v
	}
	if v := h.Get("X-Apple-Session-Token"); v != "" {
		c.session.SessionToken = v
	}
	if v := h.Get("X-Apple-TwoSV-Trust-Token"); v != "" {
		c.session.TrustToken = v
	}
	if v := h.Get("scnt"); v != "" {
		c.session.Scnt = v
	}
}

const (
	appleClientKey = "d39ba9916b7251055b22c7f910e2ea796ee65e98b2ddecea8f5dde8d9d1a815d"
	appleUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36"
)

func (c *icloudClient) authHeaders(overwrite map[string]string) map[string]string {
	h := map[string]string{
		"Accept":                           "application/json, text/javascript",
		"Content-Type":                     "application/json",
		"X-Apple-OAuth-Client-Id":          appleClientKey,
		"X-Apple-OAuth-Client-Type":        "firstPartyAuth",
		"X-Apple-OAuth-Redirect-URI":       c.ep.Home,
		"X-Apple-OAuth-Require-Grant-Code": "true",
		"X-Apple-OAuth-Response-Mode":      "web_message",
		"X-Apple-OAuth-Response-Type":      "code",
		"X-Apple-OAuth-State":              c.clientID,
		"X-Apple-Widget-Key":               appleClientKey,
		"Origin":                           c.ep.Home,
		"Referer":                          c.ep.Home + "/",
		"User-Agent":                       appleUserAgent,
	}
	if c.session.Scnt != "" {
		h["scnt"] = c.session.Scnt
	}
	if c.session.SessionID != "" {
		h["X-Apple-ID-Session-Id"] = c.session.SessionID
	}
	for k, v := range overwrite {
		h[k] = v
	}
	return h
}

func (c *icloudClient) commonHeaders(overwrite map[string]string) map[string]string {
	h := map[string]string{"Origin": c.ep.Home, "Referer": c.ep.Home + "/", "User-Agent": appleUserAgent}
	for k, v := range overwrite {
		h[k] = v
	}
	return h
}

// ---- errors ----

// icloudError is an error Apple's answer carried (legacy: icloud.Error).
type icloudError struct {
	Code    string
	Message string
}

func (e *icloudError) Error() string { return e.Code + ": " + e.Message }

var (
	// errICloudCodeWrong is a verification code Apple refused (-21669).
	errICloudCodeWrong = &icloudError{Code: "-21669", Message: "validate code wrong"}
	// errICloudGone is an HTTP 410.
	errICloudGone = &icloudError{Code: "http_410", Message: "resource gone"}
)

func hasICloudCode(err error, code string) bool {
	var e *icloudError
	return errors.As(err, &e) && e.Code == code
}

// serviceError is the error an answer's body carries in any of the four shapes
// the services use (legacy: mayErr), or nil.
func serviceError(text []byte) error {
	var one struct {
		ServiceErrors []struct {
			Code    string `json:"code"`
			Title   string `json:"title"`
			Message string `json:"message"`
		} `json:"service_errors"`
		HasError bool `json:"hasError"`
	}
	if json.Unmarshal(text, &one) == nil {
		for _, v := range one.ServiceErrors {
			if v.Code == "" || v.Code == "0" {
				continue
			}
			t1, t2 := strings.Trim(v.Title, "."), strings.Trim(v.Message, ".")
			if !strings.EqualFold(t1, t2) {
				t1 = t1 + ", " + t2
			}
			return &icloudError{Code: v.Code, Message: t1}
		}
		if one.HasError {
			bs, _ := json.Marshal(one)
			return &icloudError{Code: "1", Message: "unknown error: " + string(bs)}
		}
	}
	var two struct {
		Reason string `json:"reason"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(text, &two) == nil && two.Error != "" {
		if two.Reason == "" {
			return &icloudError{Code: "-2", Message: two.Error}
		}
		return &icloudError{Code: "-2", Message: two.Error + " " + two.Reason}
	}
	var three struct {
		Reason string `json:"reason"`
		Error  int    `json:"error"`
	}
	if json.Unmarshal(text, &three) == nil && three.Reason != "" {
		return &icloudError{Code: fmt.Sprintf("%d", three.Error), Message: three.Reason}
	}
	var four struct {
		Errors []struct {
			ErrorCode string `json:"errorCode"`
		} `json:"errors"`
	}
	if json.Unmarshal(text, &four) == nil && len(four.Errors) > 0 {
		return &icloudError{Code: "-2", Message: four.Errors[0].ErrorCode}
	}
	return nil
}
