package http

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

// CursorCodec seals approval queue positions into opaque tokens (SEC-33). A position is the id of an approval the
// caller may not see, so the token is encrypted, not just signed. The key comes from the database password, which
// every replica shares and no other system sees; a restart or a new password keeps paging working only while the
// same password is in use, and an old token is refused with 422.
type CursorCodec struct{ aead cipher.AEAD }

// queueCursorAAD binds tokens to this use, so the key can be reused elsewhere without cross-use.
var queueCursorAAD = []byte("plm approval queue cursor v1")

// NewCursorCodec derives the cursor key from the password in databaseURL. It refuses a URL without a password,
// because the key would then be guessable. The error never includes the URL.
func NewCursorCodec(databaseURL string) (*CursorCodec, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return nil, errors.New("PLM_DATABASE_URL is not a valid URL")
	}
	pw, ok := u.User.Password()
	if !ok || pw == "" {
		return nil, errors.New("PLM_DATABASE_URL must include a password: the approval queue cursor key is derived from it")
	}
	mac := hmac.New(sha256.New, []byte(pw))
	mac.Write(queueCursorAAD)
	block, err := aes.NewCipher(mac.Sum(nil)) // 32 bytes: AES-256
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &CursorCodec{aead: gcm}, nil
}

// Seal returns the token for an approval id. Each call uses a fresh nonce, so equal positions get different tokens.
func (c *CursorCodec) Seal(position string) string {
	nonce := make([]byte, c.aead.NonceSize())
	_, _ = rand.Read(nonce) // crypto/rand does not fail on supported platforms
	return base64.RawURLEncoding.EncodeToString(c.aead.Seal(nonce, nonce, []byte(position), queueCursorAAD))
}

// Open returns the position a token was sealed from. An empty token is the first page. Anything else that does
// not authenticate, including a token changed in transit or a bare id from before SEC-33, is a validation error.
func (c *CursorCodec) Open(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	ns := c.aead.NonceSize()
	if err != nil || len(raw) < ns {
		return "", kernel.Errf(kernel.CodeValidation, "invalid cursor")
	}
	pos, err := c.aead.Open(nil, raw[:ns], raw[ns:], queueCursorAAD)
	if err != nil {
		return "", kernel.Errf(kernel.CodeValidation, "invalid cursor")
	}
	return string(pos), nil
}
