package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRequiresExplicitConfiguration(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing config accepted")
	}
}

func TestLoadResolvesRelativePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("data_dir: state\nserver:\n  cert_file: tls/cert.pem\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != filepath.Join(dir, "state") || cfg.Server.CertFile != filepath.Join(dir, "tls", "cert.pem") {
		t.Fatal("paths were not resolved against config")
	}
	if cfg.Admin.InitialPassword != "" {
		t.Fatal("unexpected administrator credential default")
	}
}

func TestNonLocalListenersRequireExplicitControls(t *testing.T) {
	cfg := Default()
	cfg.Server.Listen = "0.0.0.0"
	if cfg.Validate() == nil {
		t.Fatal("cleartext management network accepted")
	}
	cfg.Server.HTTPSEnabled = true
	cfg.Proxy.Listen = "0.0.0.0"
	cfg.Proxy.PublicAddress = "gateway.example.net"
	if cfg.Validate() == nil {
		t.Fatal("unrestricted proxy network accepted")
	}
	cfg.Proxy.ClientCIDRs = []string{"192.168.20.0/24"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
