package tinvest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"sync/atomic"
	"testing"
	"time"
)

// newTLSServer — сервер с сертификатом на 127.0.0.1 от своего тестового корня; возвращает и корень.
func newTLSServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *x509.Certificate) {
	t.Helper()
	now := time.Now()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Fireball Test Root"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, root, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, root
}

// tlsClient — клиент через копию connectTransport (корни системы и Минцифры) плюс extra; dials считает
// соединения.
func tlsClient(server *httptest.Server, dials *atomic.Int32, extra ...*x509.Certificate) *Client {
	tr := connectTransport.Clone()
	pool := tr.TLSClientConfig.RootCAs.Clone()
	for _, cert := range extra {
		pool.AddCert(cert)
	}
	tr.TLSClientConfig.RootCAs = pool
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		return dial(ctx, network, address)
	}
	c := New("test-token", slog.New(slog.NewTextHandler(io.Discard, nil)), WithTransport(tr))
	c.baseURL = server.URL + "/rest/test.v1"
	c.backoffBase = time.Millisecond
	return c
}

// Корня сервера нет в пуле: ошибка сертификата и одна попытка, повтор не поможет.
func TestUnknownAuthorityNoRetry(t *testing.T) {
	var calls, dials atomic.Int32
	server, _ := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"accounts":[]}`))
	})

	_, err := tlsClient(server, &dials).GetAccounts(context.Background(), AccountStatusAll)
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) || !IsCertificateError(err) {
		t.Fatalf("err = %v, want x509.UnknownAuthorityError", err)
	}
	if got := dials.Load(); got != 1 {
		t.Errorf("попыток %d, want 1", got)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("сервер получил %d запросов, want 0", got)
	}
}

// Корень сервера в пуле: запрос проходит.
func TestTrustedRootSucceeds(t *testing.T) {
	var dials atomic.Int32
	server, root := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"accounts":[]}`))
	})

	if _, err := tlsClient(server, &dials, root).GetAccounts(context.Background(), AccountStatusAll); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Встроенные сертификаты разбираются, среди них корень Минцифры.
func TestEmbeddedCerts(t *testing.T) {
	certs, err := embeddedCerts()
	if err != nil {
		t.Fatal(err)
	}
	var root bool
	for _, cert := range certs {
		root = root || (cert.Subject.CommonName == "Russian Trusted Root CA" && cert.IsCA)
	}
	if len(certs) == 0 || !root {
		t.Errorf("встроено %d сертификатов, корень Минцифры: %v", len(certs), root)
	}
}

// Посторонние файлы папки certs (README.md) не встраиваются: в разбор идут только .cer.
func TestEmbeddedOnlyCer(t *testing.T) {
	if _, err := os.Stat("certs/README.md"); err != nil {
		t.Fatalf("certs/README.md нужен для проверки: %v", err)
	}
	err := fs.WalkDir(certFiles, "certs", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Ext(p) != ".cer" {
			t.Errorf("встроен посторонний файл %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := embeddedCerts(); err != nil {
		t.Errorf("разбор встроенных: %v", err)
	}
}

func TestParseCertsPEMAndDER(t *testing.T) {
	data, err := certFiles.ReadFile("certs/Russian_Trusted_Root_CA.cer")
	if err != nil {
		t.Fatal(err)
	}
	fromPEM, err := parseCerts(data)
	if err != nil || len(fromPEM) != 1 {
		t.Fatalf("PEM: %d сертификатов, %v", len(fromPEM), err)
	}
	block, _ := pem.Decode(data)
	fromDER, err := parseCerts(block.Bytes)
	if err != nil || len(fromDER) != 1 || !fromDER[0].Equal(fromPEM[0]) {
		t.Fatalf("DER: %d сертификатов, %v", len(fromDER), err)
	}

	sub, err := certFiles.ReadFile("certs/Russian_Trusted_Sub_CA.cer")
	if err != nil {
		t.Fatal(err)
	}
	if both, err := parseCerts(append(append(data, '\n'), sub...)); err != nil || len(both) != 2 {
		t.Errorf("два PEM подряд: %d сертификатов, %v", len(both), err)
	}

	for name, bad := range map[string][]byte{
		"не сертификат":       []byte("hello"),
		"PEM без CERTIFICATE": []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"),
	} {
		if _, err := parseCerts(bad); err == nil {
			t.Errorf("%s: ошибки нет", name)
		}
	}
}

func TestIsCertificateError(t *testing.T) {
	wrap := func(err error) error {
		return fmt.Errorf("GetAccounts: send request: %w", &url.Error{Op: "Post", URL: "https://invest", Err: err})
	}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"неизвестный корень", wrap(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), true},
		{"истёк", wrap(x509.CertificateInvalidError{Reason: x509.Expired}), true},
		{"чужое имя", wrap(x509.HostnameError{Host: "invest"}), true},
		{"нет сети", wrap(errors.New("network is unreachable")), false},
		{"503", &APIError{StatusCode: http.StatusServiceUnavailable}, false},
	}
	for _, tt := range tests {
		if got := IsCertificateError(tt.err); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
