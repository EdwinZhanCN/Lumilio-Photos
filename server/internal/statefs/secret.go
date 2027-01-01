package statefs

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/native/hostfs"
)

// Box encrypts and decrypts small application secrets with a scoped key. The
// format is the old server's: AES-256-GCM, a random 12-byte nonce prefixed to
// the sealed bytes, no associated data, so stored values keep opening.
type Box struct {
	aead cipher.AEAD
	key  []byte
}

// NewBox makes a Box from an already loaded root secret and a scope.
func NewBox(rootSecret, scope string) (*Box, error) {
	return newBox(DeriveScopedSecret(rootSecret, scope))
}

// NewBoxFromFile loads (or creates) the secret key file and makes a Box.
func NewBoxFromFile(keyFile, scope string) (*Box, error) {
	root, err := LoadOrCreateSecretKey(keyFile)
	if err != nil {
		return nil, err
	}
	return NewBox(root, scope)
}

func newBox(key []byte) (*Box, error) {
	block, err := aes.NewCipher(key) // key is always 32 bytes
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Box{aead: aead, key: key}, nil
}

// Key returns a copy of the scoped key.
func (b *Box) Key() []byte { return append([]byte(nil), b.key...) }

// Encrypt seals plaintext and prefixes the nonce.
func (b *Box) Encrypt(plaintext string) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return b.aead.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// ErrInvalidCiphertext is a ciphertext shorter than a nonce.
var ErrInvalidCiphertext = errors.New("invalid ciphertext")

// Decrypt opens what Encrypt produced.
func (b *Box) Decrypt(ciphertext []byte) (string, error) {
	n := b.aead.NonceSize()
	if len(ciphertext) < n {
		return "", ErrInvalidCiphertext
	}
	plain, err := b.aead.Open(nil, ciphertext[:n], ciphertext[n:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}

// DeriveScopedSecret is SHA-256(scope 0x00 root): the old server's derivation.
func DeriveScopedSecret(rootSecret, scope string) []byte {
	sum := sha256.Sum256([]byte(scope + "\x00" + rootSecret))
	return sum[:]
}

// LoadOrCreateSecretKey reads the root secret from an absolute path, creating
// it (64 hex characters and a newline, mode 0600, directory 0700) when absent.
// The value is a path, never secret text. An existing file is trimmed and made
// 0600; an empty one is refused.
func LoadOrCreateSecretKey(configuredPath string) (string, error) {
	keyFile := strings.TrimSpace(configuredPath)
	if keyFile == "" {
		return "", errors.New("secret key file path is required")
	}
	if !filepath.IsAbs(keyFile) {
		return "", errors.New("secret key file path must be absolute")
	}
	keyFile = filepath.Clean(keyFile)

	secret, err := readExistingSecretKey(keyFile)
	switch {
	case err == nil:
		return secret, nil
	case errors.Is(err, os.ErrNotExist):
	default:
		return "", err
	}

	if err := PrivateDir(filepath.Dir(keyFile)); err != nil {
		return "", err
	}
	random := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		return "", fmt.Errorf("generate secret key: %w", err)
	}
	secret = fmt.Sprintf("%x", random)
	// O_EXCL: a key file made by another process since the read is never replaced.
	f, err := os.OpenFile(keyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return readExistingSecretKey(keyFile)
		}
		return "", fmt.Errorf("persist secret key: %w", err)
	}
	// The umask may have narrowed the creation mode; the old server chmods too.
	if err := hostfs.ApplyFileMode(keyFile, 0o600); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("protect secret key: %w", err)
	}
	if _, err := f.WriteString(secret + "\n"); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("persist secret key: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("persist secret key: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("persist secret key: %w", err)
	}
	return secret, nil
}

// readExistingSecretKey reads, trims and protects an existing key file. A
// missing file wraps os.ErrNotExist. It never creates, so a dangling symlink
// at the key path ends in an error rather than a retry loop.
func readExistingSecretKey(keyFile string) (string, error) {
	content, err := os.ReadFile(keyFile)
	if err != nil {
		return "", fmt.Errorf("read secret key file %s: %w", keyFile, err)
	}
	secret := strings.TrimSpace(string(content))
	if secret == "" {
		return "", fmt.Errorf("secret key file is empty: %s", keyFile)
	}
	if err := hostfs.ApplyFileMode(keyFile, 0o600); err != nil {
		return "", fmt.Errorf("protect secret key: %w", err)
	}
	return secret, nil
}
