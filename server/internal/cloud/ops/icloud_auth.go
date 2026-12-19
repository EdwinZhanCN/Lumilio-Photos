package ops

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"

	"golang.org/x/crypto/pbkdf2"

	"lumilio.dev/server/internal/kernel/wait"
)

// The sign-in of the iCloud web client (legacy: icloud/auth_srp.go,
// auth_signin.go, auth_with_token.go, auth_validate_token.go,
// auth_trust_session.go, auth_sms.go): SRP-6a with Apple's variants, the
// account login that follows it, and the SMS challenge of a two-factor account.

var (
	// RFC 5054 2048-bit group.
	srpN, _ = new(big.Int).SetString(
		"AC6BDB41324A9A9BF166DE5E1389582FAF72B6651987EE07FC3192943DB56050"+
			"A37329CBB4A099ED8193E0757767A13DD52312AB4B03310DCD7F48A9DA04FD50"+
			"E8083969EDB767B0CF6095179A163AB3661A05FBD5FAAAE82918A9962F0B93B8"+
			"55F97993EC975EEAA80D740ADBF4FF747359D041D5C33EA71D281E446B14773B"+
			"CA97B43A23FB801676BD207A436C6481F1D2B9078717461A5B9D32E688F87748"+
			"544523B524B0D57D5EA77A2775D2ECFA032CFBDBF52FB3786160279004E57AE6"+
			"AF874E7303CE53299CCC041C7BC308D82A5698F3A8D0C38271AE35F8E9DBFBB6"+
			"94B5C803D89F7AE435DE236D525F54759B65E372FCD68EF20FA7111F9E4AFF73", 16)
	srpG = big.NewInt(2)
	srpK = srpComputeK()
)

// srpComputeK is k = H(N, pad(g)).
func srpComputeK() *big.Int {
	nBytes := srpN.Bytes()
	h := sha256.New()
	h.Write(nBytes)
	h.Write(padTo(srpG.Bytes(), len(nBytes)))
	return new(big.Int).SetBytes(h.Sum(nil))
}

func padTo(b []byte, length int) []byte {
	if len(b) >= length {
		return b
	}
	padded := make([]byte, length)
	copy(padded[length-len(b):], b)
	return padded
}

func srpComputeU(a, b *big.Int) *big.Int {
	n := len(srpN.Bytes())
	h := sha256.New()
	h.Write(padTo(a.Bytes(), n))
	h.Write(padTo(b.Bytes(), n))
	return new(big.Int).SetBytes(h.Sum(nil))
}

// srpDerivePassword is PBKDF2 over the SHA-256 of the password, as bytes for
// protocol s2k and as its hex text for s2k_fo.
func srpDerivePassword(password string, salt []byte, iterations int, protocol string) []byte {
	sum := sha256.Sum256([]byte(password))
	digest := sum[:]
	if protocol == "s2k_fo" {
		digest = []byte(hex.EncodeToString(sum[:]))
	}
	return pbkdf2.Key(digest, salt, iterations, 32, sha256.New)
}

// srpComputeX is x = H(salt, H(":" + derivedPassword)), no username in x.
func srpComputeX(salt, derivedPassword []byte) *big.Int {
	inner := sha256.New()
	inner.Write([]byte(":"))
	inner.Write(derivedPassword)
	h := sha256.New()
	h.Write(salt)
	h.Write(inner.Sum(nil))
	return new(big.Int).SetBytes(h.Sum(nil))
}

// srpComputeClientSession is S = (B - k * g^x) ^ (a + u * x) mod N.
func srpComputeClientSession(a, b, x, u *big.Int) *big.Int {
	kgx := new(big.Int).Mul(srpK, new(big.Int).Exp(srpG, x, srpN))
	kgx.Mod(kgx, srpN)
	diff := new(big.Int).Sub(b, kgx)
	if diff.Sign() < 0 {
		diff.Add(diff, srpN)
	}
	exp := new(big.Int).Mul(u, x)
	exp.Add(exp, a)
	return new(big.Int).Exp(diff, exp, srpN)
}

func srpComputeHAMK(a *big.Int, m, k []byte) []byte {
	h := sha256.New()
	h.Write(a.Bytes())
	h.Write(m)
	h.Write(k)
	return h.Sum(nil)
}

func srpSessionKey(s *big.Int) []byte {
	sum := sha256.Sum256(s.Bytes())
	return sum[:]
}

// srpComputeM1 is M1 = H( H(N) xor H(g) | H(I) | salt | A | B | K ), g padded to
// the width of N before it is hashed.
func srpComputeM1(a, b *big.Int, k []byte, username string, salt []byte) []byte {
	nBytes := srpN.Bytes()
	hN := sha256.Sum256(nBytes)
	hG := sha256.Sum256(padTo(srpG.Bytes(), len(nBytes)))
	x := make([]byte, 32)
	for i := range x {
		x[i] = hN[i] ^ hG[i]
	}
	hI := sha256.Sum256([]byte(username))
	h := sha256.New()
	h.Write(x)
	h.Write(hI[:])
	h.Write(salt)
	h.Write(a.Bytes())
	h.Write(b.Bytes())
	h.Write(k)
	return h.Sum(nil)
}

type srpInitResponse struct {
	Salt      string `json:"salt"`
	B         string `json:"b"`
	C         string `json:"c"`
	Iteration int    `json:"iteration"`
	Protocol  string `json:"protocol"`
}

// signIn is the SRP sign-in and the account login on its token (legacy:
// signIn).
func (c *icloudClient) signIn(dl wait.Deadline, password string) error {
	if err := c.signInSRP(dl, password); err != nil {
		return fmt.Errorf("signin failed: %w", err)
	}
	return c.authWithToken(dl)
}

func (c *icloudClient) signInSRP(dl wait.Deadline, password string) error {
	// A 256-byte private value with its top bit set (pysrp's
	// get_random_of_length).
	aBytes := make([]byte, 256)
	if _, err := rand.Read(aBytes); err != nil {
		return fmt.Errorf("generate random failed: %w", err)
	}
	aBytes[0] |= 0x80
	a := new(big.Int).SetBytes(aBytes)
	pub := new(big.Int).Exp(srpG, a, srpN)

	headers := c.authHeaders(map[string]string{"Origin": c.ep.AuthRoot, "Referer": c.ep.AuthRoot + "/"})
	initText, err := c.request(dl, &icloudReq{
		method: http.MethodPost, url: c.ep.Auth + "/signin/init", headers: headers,
		body: map[string]any{
			"a":           base64.StdEncoding.EncodeToString(pub.Bytes()),
			"accountName": c.appleID,
			"protocols":   []string{"s2k", "s2k_fo"},
		},
		expect: []int{http.StatusOK},
	})
	if err != nil {
		return fmt.Errorf("SRP signin init failed: %w", err)
	}
	var ini srpInitResponse
	if err := json.Unmarshal([]byte(initText), &ini); err != nil {
		return fmt.Errorf("SRP signin init unmarshal failed: %w, text: %s", err, initText)
	}
	salt, err := base64.StdEncoding.DecodeString(ini.Salt)
	if err != nil {
		return fmt.Errorf("decode salt failed: %w", err)
	}
	bBytes, err := base64.StdEncoding.DecodeString(ini.B)
	if err != nil {
		return fmt.Errorf("decode B failed: %w", err)
	}
	serverB := new(big.Int).SetBytes(bBytes)
	if new(big.Int).Mod(serverB, srpN).Sign() == 0 {
		return fmt.Errorf("SRP: server sent invalid B value")
	}
	u := srpComputeU(pub, serverB)
	if u.Sign() == 0 {
		return fmt.Errorf("SRP: computed u is zero")
	}
	x := srpComputeX(salt, srpDerivePassword(password, salt, ini.Iteration, ini.Protocol))
	key := srpSessionKey(srpComputeClientSession(a, serverB, x, u))
	m1 := srpComputeM1(pub, serverB, key, c.appleID, salt)
	m2 := srpComputeHAMK(pub, m1, key)

	complete := map[string]any{
		"accountName": c.appleID,
		"c":           ini.C,
		"m1":          base64.StdEncoding.EncodeToString(m1),
		"m2":          base64.StdEncoding.EncodeToString(m2),
		"rememberMe":  true,
		"trustTokens": []string{},
	}
	if c.session.TrustToken != "" {
		complete["trustTokens"] = []string{c.session.TrustToken}
	}
	_, status, err := c.requestWithStatus(dl, &icloudReq{
		method: http.MethodPost, url: c.ep.Auth + "/signin/complete", headers: headers,
		query:  map[string]string{"isRememberMeEnabled": "true"},
		body:   complete,
		expect: []int{http.StatusOK, http.StatusConflict, http.StatusPreconditionFailed},
	})
	if err != nil {
		return fmt.Errorf("SRP signin complete failed: %w", err)
	}
	// 412: a non-2FA account that needs repair.
	if status == http.StatusPreconditionFailed {
		if _, err := c.request(dl, &icloudReq{
			method: http.MethodPost, url: c.ep.Auth + "/repair/complete", headers: c.authHeaders(nil),
			body: map[string]any{}, expect: []int{http.StatusOK},
		}); err != nil {
			return fmt.Errorf("SRP repair complete failed: %w", err)
		}
	}
	return nil
}

// authWithToken is the account login on the session token (legacy:
// authWithToken).
func (c *icloudClient) authWithToken(dl wait.Deadline) error {
	text, err := c.request(dl, &icloudReq{
		method: http.MethodPost, url: c.ep.Setup + "/accountLogin", headers: c.commonHeaders(nil),
		body: map[string]any{
			"accountCountryCode": c.session.AccountCountry,
			"dsWebAuthToken":     c.session.SessionToken,
			"extended_login":     true,
			"trustToken":         c.session.TrustToken,
		},
		expect: []int{http.StatusOK},
	})
	if err != nil {
		return fmt.Errorf("authWithToken failed, err: %w", err)
	}
	data := new(icloudAccount)
	if err := json.Unmarshal([]byte(text), data); err != nil {
		return fmt.Errorf("authWithToken unmarshal failed, text: %s", text)
	}
	c.data = data
	return nil
}

// validateToken asks whether the stored session is still accepted (legacy:
// validateToken).
func (c *icloudClient) validateToken(dl wait.Deadline) error {
	text, err := c.request(dl, &icloudReq{method: http.MethodPost, url: c.ep.Setup + "/validate", headers: c.commonHeaders(nil)})
	if err != nil {
		return fmt.Errorf("validateToken failed, err: %w", err)
	}
	data := new(icloudAccount)
	if err := json.Unmarshal([]byte(text), data); err != nil {
		return fmt.Errorf("validateToken unmarshal failed, err: %w, text: %s", err, text)
	}
	c.data = data
	return nil
}

// trustSession asks Apple to trust the session, so a later sign-in needs no
// code, and logs in on the token it answers with (legacy: trustSession).
func (c *icloudClient) trustSession(dl wait.Deadline) error {
	if _, err := c.request(dl, &icloudReq{
		method: http.MethodGet, url: c.ep.Auth + "/2sv/trust", headers: c.authHeaders(nil), expect: []int{http.StatusNoContent},
	}); err != nil {
		return fmt.Errorf("trustSession failed: %w", err)
	}
	return c.authWithToken(dl)
}

// requires2FA reports whether the session still needs a verification code
// (legacy: IsRequires2FA).
func (c *icloudClient) requires2FA() bool {
	if c.data == nil || c.data.DsInfo == nil {
		return false
	}
	return c.data.DsInfo.HsaVersion == 2 && (c.data.HsaChallengeRequired || !c.data.HsaTrustedBrowser)
}

// ---- the SMS challenge ----

// icloudPhone is a trusted phone number that can receive a code.
type icloudPhone struct {
	ID                 int    `json:"id"`
	NumberWithDialCode string `json:"numberWithDialCode"`
	PushMode           string `json:"pushMode"`
}

type icloudPhoneVerification struct {
	TrustedPhoneNumbers []icloudPhone `json:"trustedPhoneNumbers"`
}

// icloudAuthOptions is the answer of GET /appleauth/auth.
type icloudAuthOptions struct {
	TrustedPhoneNumbers []icloudPhone `json:"trustedPhoneNumbers"`
	TwoSV               *struct {
		PhoneNumberVerification *icloudPhoneVerification `json:"phoneNumberVerification"`
		BridgeInitiateData      *struct {
			PhoneNumberVerification *icloudPhoneVerification `json:"phoneNumberVerification"`
		} `json:"bridgeInitiateData"`
	} `json:"twoSV"`
}

// trustedPhones lists the trusted phone numbers, from the top level of the
// options or from the places Apple moved them to; when it names none, the
// first one, which most accounts have, is assumed (legacy:
// GetTrustedPhoneNumbers).
func (c *icloudClient) trustedPhones(dl wait.Deadline) []icloudPhone {
	fallback := []icloudPhone{{ID: 1, PushMode: "sms"}}
	text, err := c.request(dl, &icloudReq{method: http.MethodGet, url: c.ep.Auth, headers: c.authHeaders(map[string]string{"Accept": "application/json"})})
	if err != nil {
		return fallback
	}
	var opts icloudAuthOptions
	if err := json.Unmarshal([]byte(text), &opts); err != nil {
		return fallback
	}
	phones := opts.TrustedPhoneNumbers
	if len(phones) == 0 && opts.TwoSV != nil {
		if pv := opts.TwoSV.PhoneNumberVerification; pv != nil && len(pv.TrustedPhoneNumbers) > 0 {
			phones = pv.TrustedPhoneNumbers
		}
		if len(phones) == 0 && opts.TwoSV.BridgeInitiateData != nil && opts.TwoSV.BridgeInitiateData.PhoneNumberVerification != nil {
			phones = opts.TwoSV.BridgeInitiateData.PhoneNumberVerification.TrustedPhoneNumbers
		}
	}
	if len(phones) == 0 {
		return fallback
	}
	return phones
}

// requestSMSCode sends a code to a trusted phone (legacy: RequestSMSCode).
func (c *icloudClient) requestSMSCode(dl wait.Deadline, phoneID int, mode string) error {
	if mode == "" {
		mode = "sms"
	}
	if _, err := c.request(dl, &icloudReq{
		method: http.MethodPut, url: c.ep.Auth + "/verify/phone",
		headers: c.authHeaders(map[string]string{"Accept": "application/json", "Content-Type": "application/json"}),
		body:    map[string]any{"phoneNumber": map[string]any{"id": phoneID}, "mode": mode},
	}); err != nil {
		return fmt.Errorf("request SMS code failed: %w", err)
	}
	return nil
}

// verifySMSCode submits the code that arrived and trusts the session (legacy:
// VerifySMSCode).
func (c *icloudClient) verifySMSCode(dl wait.Deadline, phoneID int, code, mode string) error {
	if mode == "" {
		mode = "sms"
	}
	if _, err := c.request(dl, &icloudReq{
		method: http.MethodPost, url: c.ep.Auth + "/verify/phone/securitycode",
		headers: c.authHeaders(map[string]string{"Accept": "application/json", "Content-Type": "application/json"}),
		body: map[string]any{
			"phoneNumber": map[string]any{"id": phoneID}, "securityCode": map[string]string{"code": code}, "mode": mode,
		},
		expect: []int{http.StatusOK, http.StatusNoContent},
	}); err != nil {
		if hasICloudCode(err, errICloudCodeWrong.Code) {
			return errICloudCodeWrong
		}
		return fmt.Errorf("verify SMS code failed: %w", err)
	}
	return c.trustSession(dl)
}
