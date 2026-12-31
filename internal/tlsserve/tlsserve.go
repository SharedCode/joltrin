// Package tlsserve turns TLS on for a server's listener when the operator
// points it at a certificate.
package tlsserve

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"path/filepath"

	"github.com/sharedcode/joltrin/v5/tools/k8sgate"
)

// The environment variables that hold the certificate and key file paths.
const (
	CertEnv = "JOLTRIN_TLS_CERT"
	KeyEnv  = "JOLTRIN_TLS_KEY"
	// ClientCAEnv turns on mutual TLS: every client must present a
	// certificate signed by a CA in this PEM file. It is read once at start.
	ClientCAEnv = "JOLTRIN_TLS_CLIENT_CA"
)

// FromEnv wraps ln with TLS 1.2 or later when both variables are set, and
// reports the URL scheme to print. With neither set it returns ln unchanged.
// Setting only one, or a pair that does not load, is an error: a server that
// was meant to use TLS must not quietly start without it. A renewed
// certificate is picked up without a restart.
func FromEnv(ln net.Listener, getenv func(string) string) (net.Listener, string, error) {
	cert, key, ca := getenv(CertEnv), getenv(KeyEnv), getenv(ClientCAEnv)
	if ca != "" && (cert == "" || key == "") {
		return nil, "", errors.New(ClientCAEnv + " needs " + CertEnv + " and " + KeyEnv)
	}
	if cert == "" && key == "" {
		return ln, "http", nil
	}
	if cert == "" || key == "" {
		return nil, "", errors.New("set both " + CertEnv + " and " + KeyEnv + ", or neither")
	}
	r, err := k8sgate.NewCertReloader(cert, key)
	if err != nil {
		return nil, "", err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: r.GetCertificate}
	if ca != "" {
		pem, err := os.ReadFile(filepath.Clean(ca))
		if err != nil {
			return nil, "", err
		}
		cfg.ClientCAs = x509.NewCertPool()
		if !cfg.ClientCAs.AppendCertsFromPEM(pem) {
			return nil, "", errors.New(ClientCAEnv + " holds no certificate")
		}
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return tls.NewListener(ln, cfg), "https", nil
}
