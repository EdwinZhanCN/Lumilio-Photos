package ops

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/statefs"
)

const (
	// seedBytes is the size of the random seed a link's token is derived from.
	seedBytes = 32
	// unlockLife is how long an unlocked token opens a link with a password.
	unlockLife = 24 * time.Hour
)

// The scopes the keys of the unit are derived under from the root secret, apart
// from each other and from the keys of sign-in.
const (
	hashScope    = "share.token.hash.v1"
	addressScope = "share.token.address.v1"
	unlockScope  = "share.token.unlock.v1"
)

// Keys are the unit's keys, all derived from the installation's root secret. No
// row of the catalog holds one, so a copy of the catalog alone opens no link.
type Keys struct {
	// Hash hashes a token into the form it is looked up by.
	Hash []byte
	// Address derives a link's token from the seed its row keeps, so the owner
	// can be given the link again.
	Address []byte
	// Unlock signs the tokens that open a link with a password, and keys the
	// hash of the password.
	Unlock []byte
}

// KeysOf are the keys of an installation.
func KeysOf(rootSecret string) Keys {
	return Keys{
		Hash:    statefs.DeriveScopedSecret(rootSecret, hashScope),
		Address: statefs.DeriveScopedSecret(rootSecret, addressScope),
		Unlock:  statefs.DeriveScopedSecret(rootSecret, unlockScope),
	}
}

func sum(key []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, key)
	for _, p := range parts {
		mac.Write(p)
	}
	return mac.Sum(nil)
}

var tokenText = base64.RawURLEncoding

// hash is the form a token is looked up by.
func (k Keys) hash(token string) []byte { return sum(k.Hash, []byte(token)) }

// token is the token of the link that keeps seed.
func (k Keys) token(seed []byte) string { return tokenText.EncodeToString(sum(k.Address, seed)) }

// newToken draws a seed and makes its token and the token's hash.
func (k Keys) newToken(rand io.Reader) (token string, seed, hash []byte, err error) {
	seed = make([]byte, seedBytes)
	if _, err := io.ReadFull(rand, seed); err != nil {
		return "", nil, nil, fmt.Errorf("generate share token: %w", err)
	}
	token = k.token(seed)
	return token, seed, k.hash(token), nil
}

// addressed is a link as its owner reads it: with its token while it is active,
// and without one once the address opens nothing.
func (k Keys) addressed(l share.Link, now time.Time) share.Link {
	l.Token = ""
	if share.StateOfLink(l, now) == share.Active {
		l.Token = k.token(l.TokenSeed)
	}
	return l
}

// An unlocked token stands where the token does, in the same place of a path:
// token "." expiry "." signature. The signature covers the password's hash, so
// it opens only the link whose password was given.

func (k Keys) pass(token string, expiry []byte, l share.Link) []byte {
	return sum(k.Unlock, k.hash(token), expiry, []byte(l.PasswordHash))
}

func (k Keys) unlocked(token string, until time.Time, l share.Link) string {
	expiry := binary.BigEndian.AppendUint64(nil, uint64(until.Unix()))
	return token + "." + tokenText.EncodeToString(expiry) + "." + tokenText.EncodeToString(k.pass(token, expiry, l))
}

// opens reports whether proof, what followed the token, opens the link at now.
func (k Keys) opens(token, proof string, l share.Link, now time.Time) bool {
	e, s, _ := strings.Cut(proof, ".")
	expiry, err := tokenText.DecodeString(e)
	if err != nil || len(expiry) != 8 {
		return false
	}
	sig, err := tokenText.DecodeString(s)
	if err != nil || !hmac.Equal(sig, k.pass(token, expiry, l)) {
		return false
	}
	return time.Unix(int64(binary.BigEndian.Uint64(expiry)), 0).After(now)
}

// split is a token of a path and the proof after it, if any.
func split(raw string) (token, proof string) {
	token, proof, _ = strings.Cut(strings.TrimSpace(raw), ".")
	return token, proof
}

// resolveToken is the token read of every public route: the grant of the link
// raw names. A link that expired or was revoked says so, one whose password was
// not given is locked, and an unknown or blank token, like any other failure of
// the read, is not found.
func resolveToken(c ReadCatalog, r *catalog.Reader, dl wait.Deadline, clk clock.Clock, k Keys, raw string) (store.Grant, error) {
	token, proof := split(raw)
	g, err := find(c, r, dl, clk, k, token)
	if err != nil {
		return store.Grant{}, err
	}
	if l := g.Link(); l.PasswordHash != "" && !k.opens(token, proof, l, clk.Now()) {
		return store.Grant{}, problem.Refuse(problem.SharePasswordRequired, errors.New("the share link has a password"))
	}
	return g, nil
}

// find is resolveToken before the password.
func find(c ReadCatalog, r *catalog.Reader, dl wait.Deadline, clk clock.Clock, k Keys, token string) (store.Grant, error) {
	if token == "" {
		return store.Grant{}, notFound(errors.New("missing token"))
	}
	g, err := c.Resolve(r, dl, k.hash(token), clk.Now())
	switch {
	case err == nil:
		return g, nil
	case errors.Is(err, share.ErrExpired):
		return store.Grant{}, problem.Refuse(problem.ShareExpired, err)
	case errors.Is(err, share.ErrRevoked):
		return store.Grant{}, problem.Refuse(problem.ShareRevoked, err)
	}
	return store.Grant{}, notFound(err)
}

// secret is what bcrypt is given for a password: bcrypt reads 72 bytes, fewer
// than the contract's 72 characters can take.
func (k Keys) secret(password string) []byte {
	return []byte(tokenText.EncodeToString(sum(k.Unlock, []byte("password\x00"), []byte(password))))
}

// hashPassword is the kept form of a link's password, "" for none.
func (k Keys) hashPassword(password string) (string, error) {
	if password == "" {
		return "", nil
	}
	h, err := bcrypt.GenerateFromPassword(k.secret(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash share password: %w", err)
	}
	return string(h), nil
}

func (k Keys) passwordMatches(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), k.secret(password)) == nil
}
