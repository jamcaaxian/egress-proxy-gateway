package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

func generateSelfSignedCert(cfg *config.Config) error {
	if cfg.Server.CertFile == "" || cfg.Server.KeyFile == "" || cfg.Server.CertFile == cfg.Server.KeyFile {
		return errors.New("需要独立的证书和密钥路径")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Egress Proxy Gateway"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(0, 0, 365),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	names := append([]string{"localhost", "127.0.0.1", "::1", cfg.Server.Listen, cfg.AdvertisedProxyHost()}, cfg.Server.CertNames...)
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] || name == "" {
			continue
		}
		seen[name] = true
		if ip, err := netip.ParseAddr(name); err == nil {
			if !ip.IsUnspecified() {
				cert.IPAddresses = append(cert.IPAddresses, net.IP(ip.WithZone("").AsSlice()))
			}
		} else if config.ValidHost(name) {
			cert.DNSNames = append(cert.DNSNames, name)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := writePEM(cfg.Server.KeyFile, "PRIVATE KEY", keyBytes, 0o600); err != nil {
		return err
	}
	if err := writePEM(cfg.Server.CertFile, "CERTIFICATE", der, 0o644); err != nil {
		_ = os.Remove(cfg.Server.KeyFile)
		return err
	}
	return nil
}

func writePEM(path, kind string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("创建 %s 失败: %w", path, err)
	}
	err = pem.Encode(file, &pem.Block{Type: kind, Bytes: data})
	err = errors.Join(err, file.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}
