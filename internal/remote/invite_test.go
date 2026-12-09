package remote

import (
	"strings"
	"testing"
)

func TestInviteRoundTripAndValidation(t *testing.T) {
	link, err := FormatInvite("https://homelab.tailnet.ts.net/", "abc123XYZ")
	if err != nil {
		t.Fatalf("FormatInvite() error = %v", err)
	}
	serverURL, code, ok, err := ParseInvite(link)
	if err != nil || !ok {
		t.Fatalf("ParseInvite() = (%q, %q, %v, %v)", serverURL, code, ok, err)
	}
	if serverURL != "https://homelab.tailnet.ts.net" || code != "abc123XYZ" {
		t.Fatalf("unexpected parsed invite: url=%q code=%q", serverURL, code)
	}

	if _, _, ok, err := ParseInvite("https://homelab.tailnet.ts.net"); ok || err != nil {
		t.Fatalf("plain URL should not be treated as invite: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := ParseInvite("check-usage://pair?url=http://example.com&code=abc"); !ok || err == nil {
		t.Fatalf("expected invalid HTTP non-tailnet URL in invite to fail: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := ParseInvite("check-usage://pair?url=https://homelab.tailnet.ts.net"); !ok || err == nil {
		t.Fatalf("expected invite missing code to fail: ok=%v err=%v", ok, err)
	}

	webLink, err := FormatWebInvite("https://kube.tail23234d.ts.net:8787/", "xyz789ABC")
	if err != nil {
		t.Fatalf("FormatWebInvite() error = %v", err)
	}
	if webLink != "https://kube.tail23234d.ts.net:8787/pair#code=xyz789ABC" {
		t.Fatalf("FormatWebInvite() = %q", webLink)
	}
	serverURL, code, ok, err = ParseInvite(webLink)
	if err != nil || !ok || serverURL != "https://kube.tail23234d.ts.net:8787" || code != "xyz789ABC" {
		t.Fatalf("ParseInvite(webLink) = (%q, %q, %v, %v)", serverURL, code, ok, err)
	}
	if _, _, ok, err := ParseInvite("http://example.com/pair#code=abc"); !ok || err == nil {
		t.Fatalf("expected public HTTP web invite to fail: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := ParseInvite("https://homelab.tailnet.ts.net/pair"); !ok || err == nil {
		t.Fatalf("expected web invite without code to fail: ok=%v err=%v", ok, err)
	}
}

func TestFormatInviteUsesURLThenCodeOrder(t *testing.T) {
	link, err := FormatInvite("https://cu.tail23234d.ts.net/", "abc+123/XYZ")
	if err != nil {
		t.Fatalf("FormatInvite() error = %v", err)
	}
	want := "check-usage://pair?url=https%3A%2F%2Fcu.tail23234d.ts.net&code=abc%2B123%2FXYZ"
	if link != want {
		t.Fatalf("FormatInvite() = %q, want %q", link, want)
	}
	serverURL, code, ok, err := ParseInvite(link)
	if err != nil || !ok || serverURL != "https://cu.tail23234d.ts.net" || code != "abc+123/XYZ" {
		t.Fatalf("ParseInvite(%q) = (%q, %q, %v, %v)", link, serverURL, code, ok, err)
	}
}

func TestParseInviteAcceptsBothForms(t *testing.T) {
	const origin = "https://cu.tail23234d.ts.net"
	accepted := map[string]string{
		"app link":              "check-usage://pair?url=https%3A%2F%2Fcu.tail23234d.ts.net&code=abc123",
		"app link sorted keys":  "check-usage://pair?code=abc123&url=https%3A%2F%2Fcu.tail23234d.ts.net%2F",
		"app link upper scheme": "CHECK-USAGE://PAIR?url=https%3A%2F%2Fcu.tail23234d.ts.net&code=abc123",
		"web link":              "https://cu.tail23234d.ts.net/pair#code=abc123",
		"web link slash":        "https://cu.tail23234d.ts.net/pair/#code=abc123",
		"web link whitespace":   "  https://cu.tail23234d.ts.net/pair#code=abc123\n",
	}
	for name, link := range accepted {
		serverURL, code, ok, err := ParseInvite(link)
		if err != nil || !ok || serverURL != origin || code != "abc123" {
			t.Errorf("%s: ParseInvite(%q) = (%q, %q, %v, %v)", name, link, serverURL, code, ok, err)
		}
	}

	if _, _, ok, err := ParseInvite("https://example.ts.net/cu/pair#code=abc123"); !ok || err == nil || !strings.Contains(err.Error(), "/cu") {
		t.Errorf("prefixed web link should be recognised and rejected with the prefix named: ok=%v err=%v", ok, err)
	}
	for _, notInvite := range []string{"https://cu.tail23234d.ts.net", "https://cu.tail23234d.ts.net/repair#code=abc", "https://cu.tail23234d.ts.net/pair/extra#code=abc"} {
		if _, _, ok, err := ParseInvite(notInvite); ok || err != nil {
			t.Errorf("ParseInvite(%q) should not be an invite: ok=%v err=%v", notInvite, ok, err)
		}
	}
}
