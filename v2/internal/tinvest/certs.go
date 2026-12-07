package tinvest

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
)

// certFiles — корневой и промежуточные сертификаты Минцифры (Russian Trusted Root CA) с gosuslugi.ru/crt:
// на чистой Windows их нет в системе, а брокер подписан ими. Только .cer (внутри PEM или DER): README
// и прочие файлы папки не встраиваются.
//
//go:embed certs/*.cer
var certFiles embed.FS

// rootCAs — системные корни плюс встроенные сертификаты, только для нашего транспорта. Системный пул
// недоступен — только встроенные, а ошибка возвращается для лога.
func rootCAs() (*x509.CertPool, error) {
	extra, err := embeddedCerts()
	if err != nil {
		return nil, err
	}
	pool, sysErr := x509.SystemCertPool()
	if sysErr != nil {
		pool = x509.NewCertPool()
		sysErr = fmt.Errorf("system cert pool: %w", sysErr)
	}
	for _, cert := range extra {
		pool.AddCert(cert)
	}
	return pool, sysErr
}

// embeddedCerts разбирает все файлы из certs.
func embeddedCerts() ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	err := fs.WalkDir(certFiles, "certs", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := certFiles.ReadFile(path)
		if err != nil {
			return err
		}
		parsed, err := parseCerts(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		certs = append(certs, parsed...)
		return nil
	})
	return certs, err
}

// parseCerts — сертификаты из PEM (один или несколько блоков CERTIFICATE) или из DER.
func parseCerts(data []byte) ([]*x509.Certificate, error) {
	if !bytes.Contains(data, []byte("-----BEGIN")) {
		cert, err := x509.ParseCertificate(data)
		if err != nil {
			return nil, err
		}
		return []*x509.Certificate{cert}, nil
	}
	var certs []*x509.Certificate
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, errors.New("no certificates in PEM")
	}
	return certs, nil
}

// IsCertificateError — сертификат сервера не прошёл проверку: неизвестный корень, истёк, чужое имя.
// Повтор не поможет.
func IsCertificateError(err error) bool {
	var verifyErr *tls.CertificateVerificationError
	var unknownErr x509.UnknownAuthorityError
	var invalidErr x509.CertificateInvalidError
	var hostErr x509.HostnameError
	var rootsErr x509.SystemRootsError
	return errors.As(err, &verifyErr) || errors.As(err, &unknownErr) || errors.As(err, &invalidErr) ||
		errors.As(err, &hostErr) || errors.As(err, &rootsErr)
}
