//go:build windows

package netproxy

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestProtectRoundTrip(t *testing.T) {
	for _, plain := range []string{"s3cret", "pässwörd with spaces & ünicode ✓", string(bytes.Repeat([]byte("x"), 4000))} {
		enc, err := Protect(plain)
		if err != nil {
			t.Fatal(err)
		}
		if enc == "" || enc == plain {
			t.Fatalf("the stored form must not be the password itself: %q", enc)
		}
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil || bytes.Contains(raw, []byte(plain)) {
			t.Fatalf("the stored bytes must not contain the password in clear (decode err %v)", err)
		}
		if got, err := Unprotect(enc); err != nil || got != plain {
			t.Fatalf("round trip = %q, %v; want %q", got, err, plain)
		}
	}
}

func TestProtectEmptyAndBadInput(t *testing.T) {
	if enc, err := Protect(""); err != nil || enc != "" {
		t.Errorf("an empty password stays empty: %q, %v", enc, err)
	}
	if got, err := Unprotect(""); err != nil || got != "" {
		t.Errorf("an empty blob is an empty password: %q, %v", got, err)
	}
	if _, err := Unprotect("not base64 !!"); err == nil {
		t.Error("garbage must be rejected")
	}
	if _, err := Unprotect(base64.StdEncoding.EncodeToString([]byte("valid base64 but not a DPAPI blob"))); err == nil {
		t.Error("a blob Windows did not produce must be rejected")
	}
	// Two encryptions of the same password differ, so equal passwords do not show in the file.
	a, _ := Protect("same")
	b, _ := Protect("same")
	if a == b {
		t.Error("DPAPI output should be randomized")
	}
}
