// Package secrets encrypts values PLM stores, such as the directory bind password (ADR-0021). AES-256-GCM
// under a key from the environment (PLM_SECRETS_KEY, optionally PLM_SECRETS_KEY_PREVIOUS for rotation).
//
// A ciphertext blob is: one byte of key ID length, the key ID, a 12-byte nonce, then the sealed data. The key
// ID is authenticated as additional data, so the blob cannot be re-labelled with another key.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Errors. None of them carries key material or the plaintext.
var (
	ErrDisabled   = errors.New("no secrets key is configured")
	ErrUnknownKey = errors.New("the ciphertext was sealed with a key that is not configured")
	ErrDecrypt    = errors.New("the ciphertext cannot be decrypted")
	ErrMalformed  = errors.New("the ciphertext is malformed")
)

const keyBytes = 32

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Keyring holds the current key (used to seal) and the previous keys (used only to open). The zero value is
// disabled: nothing can be sealed.
type Keyring struct {
	currentID string
	current   cipher.AEAD
	opened    map[string]cipher.AEAD // every configured key, by ID
}

// NewKeyring builds a keyring from PLM_SECRETS_KEY (current) and PLM_SECRETS_KEY_PREVIOUS. Both are
// "<keyid>:<base64 of 32 bytes>". An empty current key gives a disabled keyring; a previous key without a
// current one is refused.
func NewKeyring(current, previous string) (*Keyring, error) {
	k := &Keyring{opened: map[string]cipher.AEAD{}}
	if current == "" {
		if previous != "" {
			return nil, errors.New("PLM_SECRETS_KEY_PREVIOUS needs PLM_SECRETS_KEY")
		}
		return k, nil
	}
	id, aead, err := parseKey(current)
	if err != nil {
		return nil, fmt.Errorf("PLM_SECRETS_KEY: %w", err)
	}
	k.currentID, k.current, k.opened[id] = id, aead, aead
	if previous != "" {
		pid, paead, err := parseKey(previous)
		if err != nil {
			return nil, fmt.Errorf("PLM_SECRETS_KEY_PREVIOUS: %w", err)
		}
		if pid == id {
			return nil, errors.New("PLM_SECRETS_KEY_PREVIOUS must have a different key ID from PLM_SECRETS_KEY")
		}
		k.opened[pid] = paead
	}
	return k, nil
}

// parseKey reads "<keyid>:<base64>". Its errors never echo the value.
func parseKey(s string) (string, cipher.AEAD, error) {
	id, enc, ok := strings.Cut(s, ":")
	if !ok || !keyIDPattern.MatchString(id) {
		return "", nil, errors.New("must be <keyid>:<base64 of 32 bytes>, the key ID being 1 to 64 letters, digits, dots, dashes or underscores")
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) != keyBytes {
		return "", nil, errors.New("the key must be base64 of exactly 32 bytes")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return "", nil, errors.New("the key cannot be used")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", nil, errors.New("the key cannot be used")
	}
	return id, aead, nil
}

// Enabled reports whether a current key is configured, so Seal can run.
func (k *Keyring) Enabled() bool { return k != nil && k.current != nil }

// KeyID returns the ID of the key that seals new values, or "" when disabled.
func (k *Keyring) KeyID() string {
	if !k.Enabled() {
		return ""
	}
	return k.currentID
}

// Seal encrypts plain under the current key. It returns the blob and the key ID.
func (k *Keyring) Seal(plain []byte) ([]byte, string, error) {
	if !k.Enabled() {
		return nil, "", ErrDisabled
	}
	nonce := make([]byte, k.current.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, "", err
	}
	header := append([]byte{byte(len(k.currentID))}, k.currentID...)
	blob := append(header, nonce...)
	blob = k.current.Seal(blob, nonce, plain, header)
	return blob, k.currentID, nil
}

// Open decrypts a blob sealed by Seal under the current or a previous key.
func (k *Keyring) Open(blob []byte) ([]byte, error) {
	if len(blob) < 1 {
		return nil, ErrMalformed
	}
	idLen := int(blob[0])
	if idLen == 0 || len(blob) < 1+idLen {
		return nil, ErrMalformed
	}
	header := blob[:1+idLen]
	id := string(blob[1 : 1+idLen])
	aead, ok := k.opened[id]
	if !ok {
		return nil, ErrUnknownKey
	}
	rest := blob[1+idLen:]
	if len(rest) < aead.NonceSize() {
		return nil, ErrMalformed
	}
	nonce, sealed := rest[:aead.NonceSize()], rest[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, sealed, header)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// BlobKeyID returns the key ID a blob was sealed with, without decrypting it.
func BlobKeyID(blob []byte) (string, error) {
	if len(blob) < 1 || len(blob) < 1+int(blob[0]) || blob[0] == 0 {
		return "", ErrMalformed
	}
	return string(blob[1 : 1+int(blob[0])]), nil
}
