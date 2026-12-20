package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func writePair(t *testing.T, dir, cn string, mod time.Time) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	for name, block := range map[string]*pem.Block{
		"tls.crt": {Type: "CERTIFICATE", Bytes: der},
		"tls.key": {Type: "EC PRIVATE KEY", Bytes: kb},
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, mod, mod)
	}
}

func cn(t *testing.T, r *CertReloader) string {
	t.Helper()
	c, err := r.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(c.Certificate[0])
	return leaf.Subject.CommonName
}

func TestCertReloader(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := NewCertReloader(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), log); err == nil {
		t.Fatal("missing files must fail fast")
	}

	t0 := time.Now().Add(-time.Minute)
	writePair(t, dir, "first", t0)
	r, err := NewCertReloader(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), log)
	if err != nil {
		t.Fatal(err)
	}
	if got := cn(t, r); got != "first" {
		t.Fatalf("cn=%s", got)
	}

	writePair(t, dir, "rotated", t0.Add(30*time.Second))
	if got := cn(t, r); got != "rotated" {
		t.Fatalf("rotation not picked up, cn=%s", got)
	}

	_ = os.WriteFile(filepath.Join(dir, "tls.crt"), []byte("garbage"), 0o600)
	if got := cn(t, r); got != "rotated" {
		t.Fatalf("broken rotation must keep previous cert, cn=%s", got)
	}
}

func TestRoutes(t *testing.T) {
	var ready atomic.Bool
	h := Routes(http.NotFoundHandler(), &ready)
	get := func(path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code
	}
	if get("/healthz") != 200 || get("/health") != 200 || get("/metrics") != 200 {
		t.Fatal("health and metrics must be served")
	}
	if get("/readyz") != 503 {
		t.Fatal("readyz must fail until ready")
	}
	ready.Store(true)
	if get("/readyz") != 200 {
		t.Fatal("readyz must pass once ready")
	}
}
