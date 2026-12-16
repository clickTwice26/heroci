package secrets

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	secret := "p@ss w/rd+1"
	m := NewMasker([]string{secret, "on", "-----BEGIN KEY-----\nabcdefgh\n-----END KEY-----"})
	for _, line := range []string{
		"password is " + secret,
		"basic " + base64.StdEncoding.EncodeToString([]byte(secret)),
		"url " + base64.RawURLEncoding.EncodeToString([]byte(secret)),
		"https://h/?p=" + url.QueryEscape(secret),
		"path /" + url.PathEscape(secret),
		"key line abcdefgh",
	} {
		got := m.Mask(line)
		if strings.Contains(got, "rd+1") || strings.Contains(got, "abcdefgh") || !strings.Contains(got, "***") {
			t.Errorf("Mask(%q) = %q", line, got)
		}
	}
	if got := m.Mask("debug on"); got != "debug on" {
		t.Errorf("short value masked: %q", got)
	}
}

func TestMaskLongestFirst(t *testing.T) {
	m := NewMasker([]string{"abcd", "abcdefgh"})
	if got := m.Mask("x abcdefgh y"); got != "x *** y" {
		t.Errorf("got %q", got)
	}
}

func TestNilMasker(t *testing.T) {
	var m *Masker
	if m.Mask("a") != "a" || NewMasker(nil).Mask("abcd") != "abcd" {
		t.Error("empty masker changed a line")
	}
}
