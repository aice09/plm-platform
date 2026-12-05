package http

import (
	"strings"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

func TestCursorCodecRoundTripsAndHidesThePosition(t *testing.T) {
	c, err := NewCursorCodec("postgres://plm:secret-pw@db.example:5432/plm?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pos := kernel.NewID().String()
	tok := c.Seal(pos)
	if strings.Contains(tok, pos) || strings.Contains(tok, strings.ReplaceAll(pos, "-", "")) {
		t.Fatalf("token %q shows the position", tok)
	}
	if again := c.Seal(pos); again == tok {
		t.Fatal("equal positions must seal to different tokens")
	}
	got, err := c.Open(tok)
	if err != nil || got != pos {
		t.Fatalf("Open = %q, %v; want %q", got, err, pos)
	}
	if got, err := c.Open(""); err != nil || got != "" {
		t.Fatalf("empty token is the first page, got %q, %v", got, err)
	}
}

func TestCursorCodecRefusesForgedTokens(t *testing.T) {
	c, _ := NewCursorCodec("postgres://plm:secret-pw@db.example/plm")
	other, _ := NewCursorCodec("postgres://plm:other-pw@db.example/plm")
	pos := kernel.NewID().String()
	tok := c.Seal(pos)

	flipped := []byte(tok)
	flipped[len(flipped)-3] ^= 0x01 // one changed symbol inside the ciphertext: the tag must not verify
	cases := map[string]string{
		"bare id":      pos,
		"tampered":     string(flipped),
		"other key":    other.Seal(pos),
		"short":        "AAAA",
		"not base64":   "%%%",
		"nonce only":   tok[:16],
		"truncated":    tok[:len(tok)-1],
		"empty string": " ",
	}
	for name, bad := range cases {
		if bad == tok {
			t.Fatalf("%s: test case equals the valid token", name)
		}
		if _, err := c.Open(bad); kernel.CodeOf(err) != kernel.CodeValidation {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
}

func TestCursorCodecNeedsAPassword(t *testing.T) {
	for _, dsn := range []string{"postgres://plm@db.example/plm", "postgres://db.example/plm?sslmode=require", "://broken"} {
		_, err := NewCursorCodec(dsn)
		if err == nil {
			t.Fatalf("%q: a URL without a password must be refused", dsn)
		}
		if strings.Contains(err.Error(), dsn) {
			t.Fatalf("error must not echo the database URL: %v", err)
		}
	}
}
