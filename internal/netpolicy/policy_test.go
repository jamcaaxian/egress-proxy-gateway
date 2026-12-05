package netpolicy

import (
	"net/netip"
	"testing"
)

func TestDestinationPolicy(t *testing.T) {
	p := &Policy{private: []string{"10.0.5.0/24"}, local: map[netip.Addr]bool{netip.MustParseAddr("10.0.5.1"): true}}
	for _, label := range []string{"127.0.0.1", "::ffff:127.0.0.1", "::1", "169.254.169.254", "fe80::1", "10.0.5.1", "10.0.6.2", "64:ff9b::c000:201"} {
		if p.Allowed(netip.MustParseAddr(label)) {
			t.Errorf("protected address %s allowed", label)
		}
	}
	if !p.Direct(netip.MustParseAddr("10.0.5.2")) {
		t.Error("explicit direct subnet blocked")
	}
	if !p.Allowed(netip.MustParseAddr("93.184.215.14")) {
		t.Error("public address blocked")
	}
}

func TestURLAndRedirectPolicies(t *testing.T) {
	if _, err := ValidateURL("https://origin.example.net/values", false, []string{"origin.example.net"}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"http://origin.example.net", "https://other.example.org", "https://person:password@origin.example.net"} {
		if _, err := ValidateURL(input, false, []string{"origin.example.net"}); err == nil {
			t.Error("disallowed URL accepted")
		}
	}
}
