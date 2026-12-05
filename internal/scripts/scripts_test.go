package scripts

import (
	"slices"
	"strings"
	"testing"
)

func TestPlatformScriptFormats(t *testing.T) {
	_, content, mime, err := Generate(OSWindows, "proxy.example.net", 7890, "reg")
	if err != nil || mime != "text/plain; charset=utf-16le" || !slices.Equal([]byte(content[:4]), []byte{0xff, 0xfe, 'W', 0}) {
		t.Fatal("registry file is not UTF-16LE with BOM")
	}
	_, content, _, err = Generate(OSLinux, "2001:db8::21", 7890, "")
	if err != nil || !strings.Contains(content, "http://[2001:db8::21]:7890") || !strings.Contains(content, "source ./set-proxy.sh") {
		t.Fatal("Linux script did not include valid IPv6 and sourcing instructions")
	}
}
