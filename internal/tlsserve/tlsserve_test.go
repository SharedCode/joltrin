package tlsserve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// pair writes a self-signed certificate for 127.0.0.1 and returns the paths and
// a pool that trusts it.
func pair(t *testing.T, notAfter time.Time) (string, string, *x509.CertPool) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: notAfter, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return certFile, keyFile, pool
}

func env(cert, key string) func(string) string {
	return func(n string) string { return map[string]string{CertEnv: cert, KeyEnv: key}[n] }
}

func serve(t *testing.T, cert, key string) string {
	t.Helper()
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, scheme, err := FromEnv(raw, env(cert, key))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return scheme + "://" + raw.Addr().String()
}

func get(url string, pool *x509.CertPool, maxVersion uint16) error {
	c := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MaxVersion: maxVersion}}}
	res, err := c.Get(url)
	if err == nil {
		res.Body.Close()
	}
	return err
}

func TestTLS(t *testing.T) {
	cert, key, pool := pair(t, time.Now().Add(time.Hour))
	url := serve(t, cert, key)
	if err := get(url, pool, 0); err != nil {
		t.Fatalf("trusted certificate: %v", err)
	}
	if err := get(url, x509.NewCertPool(), 0); err == nil {
		t.Fatal("an untrusted certificate was accepted")
	}
	if err := get(url, pool, tls.VersionTLS11); err == nil {
		t.Fatal("TLS 1.1 was accepted")
	}
	oldCert, oldKey, oldPool := pair(t, time.Now().Add(-time.Hour))
	if err := get(serve(t, oldCert, oldKey), oldPool, 0); err == nil {
		t.Fatal("an expired certificate was accepted")
	}
}

func TestNeverFallsBackToPlainHTTP(t *testing.T) {
	cert, key, _ := pair(t, time.Now().Add(time.Hour))
	for name, e := range map[string]func(string) string{
		"cert only": env(cert, ""), "key only": env("", key),
		"missing file": env(cert+".nope", key), "swapped": env(key, cert),
	} {
		if _, _, err := FromEnv(nil, e); err == nil {
			t.Errorf("%s: started without TLS", name)
		}
	}
	if _, scheme, err := FromEnv(nil, env("", "")); err != nil || scheme != "http" {
		t.Errorf("unset: %s %v", scheme, err)
	}
}
