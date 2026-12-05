package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// testKey returns a fresh "<id>:<base64>" key string. Keys are generated per test; none is stored.
func testKey(t *testing.T, id string) string {
	t.Helper()
	raw := make([]byte, keyBytes)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return id + ":" + base64.StdEncoding.EncodeToString(raw)
}

func mustRing(t *testing.T, current, previous string) *Keyring {
	t.Helper()
	k, err := NewKeyring(current, previous)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundTrip(t *testing.T) {
	k := mustRing(t, testKey(t, "k1"), "")
	plain := []byte("bind-password-value")
	blob, id, err := k.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if id != "k1" || k.KeyID() != "k1" {
		t.Fatalf("key id: seal %q, ring %q", id, k.KeyID())
	}
	if bytes.Contains(blob, plain) {
		t.Fatal("ciphertext contains the plaintext")
	}
	if got, err := BlobKeyID(blob); err != nil || got != "k1" {
		t.Fatalf("BlobKeyID: %q %v", got, err)
	}
	got, err := k.Open(blob)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open: %q %v", got, err)
	}
	// A random nonce: two seals of the same value differ.
	again, _, _ := k.Seal(plain)
	if bytes.Equal(blob, again) {
		t.Fatal("two seals of one value are identical")
	}
}

func TestWrongKeyFails(t *testing.T) {
	blob, _, _ := mustRing(t, testKey(t, "k1"), "").Seal([]byte("x"))
	// Same key ID, different material: the tag check must fail.
	other := mustRing(t, testKey(t, "k1"), "")
	if _, err := other.Open(blob); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
}

func TestTamperedCiphertextFails(t *testing.T) {
	k := mustRing(t, testKey(t, "k1"), "")
	blob, _, _ := k.Seal([]byte("x"))
	for _, i := range []int{len(blob) - 1, 1 + 2 + 3} { // a tag byte, a nonce byte
		bad := bytes.Clone(blob)
		bad[i] ^= 0x01
		if _, err := k.Open(bad); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("tampered byte %d: %v", i, err)
		}
	}
	// Re-labelling the blob with another configured key ID is refused: the ID is authenticated as data.
	// Same key material under two IDs, so only the authenticated ID differs.
	k1 := testKey(t, "k1")
	both := mustRing(t, k1, "k2:"+strings.SplitN(k1, ":", 2)[1])
	sealed, _, _ := both.Seal([]byte("x"))
	relabelled := append([]byte{2, 'k', '2'}, sealed[3:]...)
	if _, err := both.Open(relabelled); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("relabelled blob: %v", err)
	}
}

func TestPreviousKeyDecrypts(t *testing.T) {
	old := testKey(t, "old")
	blob, _, _ := mustRing(t, old, "").Seal([]byte("secret"))
	rotated := mustRing(t, testKey(t, "new"), old)
	got, err := rotated.Open(blob)
	if err != nil || string(got) != "secret" {
		t.Fatalf("previous key: %q %v", got, err)
	}
	if rotated.KeyID() != "new" {
		t.Fatalf("current key after rotation: %q", rotated.KeyID())
	}
	newBlob, id, _ := rotated.Seal([]byte("secret"))
	if id != "new" {
		t.Fatalf("seal after rotation used %q", id)
	}
	if _, err := mustRing(t, old, "").Open(newBlob); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("a ring without the new key opened it: %v", err)
	}
}

func TestUnknownKeyIDFails(t *testing.T) {
	blob, _, _ := mustRing(t, testKey(t, "gone"), "").Seal([]byte("x"))
	if _, err := mustRing(t, testKey(t, "k1"), "").Open(blob); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key id: %v", err)
	}
}

func TestMalformedBlobs(t *testing.T) {
	k := mustRing(t, testKey(t, "k1"), "")
	for _, blob := range [][]byte{nil, {0}, {5, 'k'}, {2, 'k', '1'}} {
		if _, err := k.Open(blob); err == nil {
			t.Fatalf("opened malformed %v", blob)
		}
	}
}

func TestDisabledKeyring(t *testing.T) {
	k := mustRing(t, "", "")
	if k.Enabled() || k.KeyID() != "" {
		t.Fatal("empty key must be disabled")
	}
	if _, _, err := k.Seal([]byte("x")); !errors.Is(err, ErrDisabled) {
		t.Fatalf("seal when disabled: %v", err)
	}
	var nilRing *Keyring
	if nilRing.Enabled() {
		t.Fatal("nil keyring must be disabled")
	}
}

func TestInvalidKeysAreRefusedWithoutEchoingThem(t *testing.T) {
	secret := "k1:" + base64.StdEncoding.EncodeToString([]byte("too-short"))
	cases := map[string][2]string{
		"no id":         {base64.StdEncoding.EncodeToString(make([]byte, 32)), ""},
		"short key":     {secret, ""},
		"bad id":        {"bad id:" + base64.StdEncoding.EncodeToString(make([]byte, 32)), ""},
		"previous only": {"", testKey(t, "old")},
		"same ids":      {testKey(t, "k1"), testKey(t, "k1")},
	}
	for name, c := range cases {
		_, err := NewKeyring(c[0], c[1])
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
		for _, v := range []string{c[0], c[1]} {
			if v != "" && len(v) > 8 && strings.Contains(err.Error(), v) {
				t.Fatalf("%s: error echoes key material", name)
			}
		}
	}
}
