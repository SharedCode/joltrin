// Package tlsserve turns TLS on for a server's listener when the operator
// points it at a certificate.
package tlsserve

import (
	"crypto/tls"
	"errors"
	"net"

	"github.com/sharedcode/joltrin/v5/tools/k8sgate"
)

// The environment variables that hold the certificate and key file paths.
const (
	CertEnv = "JOLTRIN_TLS_CERT"
	KeyEnv  = "JOLTRIN_TLS_KEY"
)

// FromEnv wraps ln with TLS 1.2 or later when both variables are set, and
// reports the URL scheme to print. With neither set it returns ln unchanged.
// Setting only one, or a pair that does not load, is an error: a server that
// was meant to use TLS must not quietly start without it. A renewed
// certificate is picked up without a restart.
func FromEnv(ln net.Listener, getenv func(string) string) (net.Listener, string, error) {
	cert, key := getenv(CertEnv), getenv(KeyEnv)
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
	return tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: r.GetCertificate}), "https", nil
}
