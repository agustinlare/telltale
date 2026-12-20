// Package server wires HTTP routes, TLS with certificate hot-reload, and health endpoints.
package server

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Routes builds the mux. ready gates /readyz so pods drain before shutdown.
func Routes(validate http.Handler, ready *atomic.Bool) http.Handler {
	ok := func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }
	mux := http.NewServeMux()
	mux.Handle("/validate", validate)
	mux.HandleFunc("/healthz", ok)
	mux.HandleFunc("/health", ok) // backward compatibility with <= 0.1 probes
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		ok(w, r)
	})
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}

// CertReloader serves the key pair from disk and reloads it when the files change,
// so rotations by cert-manager or the OpenShift service CA need no restart.
type CertReloader struct {
	certFile, keyFile string
	log               *slog.Logger

	mu      sync.Mutex
	cert    *tls.Certificate
	modTime time.Time
}

// NewCertReloader loads the pair once, failing fast if it is missing or invalid.
func NewCertReloader(certFile, keyFile string, log *slog.Logger) (*CertReloader, error) {
	r := &CertReloader{certFile: certFile, keyFile: keyFile, log: log}
	if _, err := r.GetCertificate(nil); err != nil {
		return nil, err
	}
	return r, nil
}

// GetCertificate implements tls.Config.GetCertificate.
func (r *CertReloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	certInfo, cerr := os.Stat(r.certFile)
	keyInfo, kerr := os.Stat(r.keyFile)
	if cerr != nil || kerr != nil {
		if r.cert != nil {
			return r.cert, nil // mid-rotation (Secret volumes swap a symlink): keep serving the old pair
		}
		return nil, fmt.Errorf("tls files not found (%s, %s)", r.certFile, r.keyFile)
	}
	mod := certInfo.ModTime()
	if keyInfo.ModTime().After(mod) {
		mod = keyInfo.ModTime()
	}
	if r.cert != nil && mod.Equal(r.modTime) {
		return r.cert, nil
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		if r.cert != nil {
			r.log.Warn("tls reload failed, keeping previous certificate", "error", err)
			return r.cert, nil
		}
		return nil, fmt.Errorf("load tls key pair: %w", err)
	}
	if r.cert != nil {
		r.log.Info("tls certificate reloaded")
	}
	r.cert, r.modTime = &cert, mod
	return r.cert, nil
}

// TLSConfig returns a server config backed by the reloader.
func (r *CertReloader) TLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: r.GetCertificate}
}
