package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

func availablePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return n
}

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Server.WebPort = availablePort(t)
	cfg.Proxy.Port = availablePort(t)
	cfg.Admin.InitialPassword = "fixture-owner-password"
	return cfg
}

func TestStartupRequiresProxyListener(t *testing.T) {
	cfg := testConfig(t)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	cfg.Proxy.Port = occupied.Addr().(*net.TCPAddr).Port
	g, err := startGateway(cfg)
	if g != nil {
		g.stop()
		t.Fatal("reported ready with unavailable proxy listener")
	}
	if err == nil || !strings.Contains(err.Error(), "TCP") {
		t.Fatalf("unexpected startup error: %v", err)
	}
	web, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Server.WebPort)))
	if err != nil {
		t.Fatalf("failed startup leaked Web listener: %v", err)
	}
	web.Close()
}

func TestGeneratedCertificateAndHTTPSReadiness(t *testing.T) {
	cfg := testConfig(t)
	cfg.Server.HTTPSEnabled = true
	cfg.Server.CertFile = filepath.Join(cfg.DataDir, "cert.pem")
	cfg.Server.KeyFile = filepath.Join(cfg.DataDir, "key.pem")
	cfg.Server.CertNames = []string{"gateway.example.net"}
	if err := generateSelfSignedCert(cfg); err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(cfg.Server.CertFile, cfg.Server.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := cert.VerifyHostname("gateway.example.net"); err != nil {
		t.Fatal(err)
	}
	if err := generateSelfSignedCert(cfg); err == nil {
		t.Fatal("existing certificate files were overwritten")
	}
	g, err := startGateway(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer g.stop()
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(cfg.Server.CertFile)
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		t.Fatalf("cannot load fixture root: %v", err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}, Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Get("https://" + g.server.Addr + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ready":true`) {
		t.Fatalf("HTTPS readiness: %d %s %v", response.StatusCode, body, err)
	}
}
