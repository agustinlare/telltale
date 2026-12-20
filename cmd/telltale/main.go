// Command telltale is a Kubernetes validating admission webhook that reports who deleted
// Namespaces and Argo CD Applications. It never blocks a request.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/agustinlare/telltale/internal/config"
	"github.com/agustinlare/telltale/internal/notifier"
	"github.com/agustinlare/telltale/internal/notifier/discord"
	"github.com/agustinlare/telltale/internal/notifier/slack"
	"github.com/agustinlare/telltale/internal/notifier/smtp"
	"github.com/agustinlare/telltale/internal/notifier/teams"
	"github.com/agustinlare/telltale/internal/notifier/webhook"
	"github.com/agustinlare/telltale/internal/server"
	admission "github.com/agustinlare/telltale/internal/webhook"
)

var version = "dev" // set with -ldflags "-X main.version=..."

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	log := newLogger(cfg)
	slog.SetDefault(log)
	if err != nil {
		return err
	}

	n := newNotifier(cfg)
	// Never log WEBHOOK_URL or SMTP credentials.
	log.Info("starting telltale", "version", version, "transport", n.Name(), "cluster", cfg.ClusterName,
		"tls", !cfg.TLSDisabled, "dedupWindow", cfg.DedupWindow, "queueSize", cfg.QueueSize)

	dispatcher := notifier.NewDispatcher(n, cfg.QueueSize, cfg.NotifyTimeout, cfg.DedupWindow, log)
	handler := &admission.Handler{
		Cluster: cfg.ClusterName,
		Filter: admission.Filter{
			ExcludedNamespaces:        cfg.ExcludedNamespaces,
			ExcludedNamespacePrefixes: cfg.ExcludedNamespacePrefixes,
		},
		Enqueue: dispatcher.Enqueue,
		Log:     log,
	}

	var ready atomic.Bool
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.Routes(handler, &ready),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if !cfg.TLSDisabled {
		certs, err := server.NewCertReloader(cfg.TLSCertFile, cfg.TLSKeyFile, log)
		if err != nil {
			return err // the API server only speaks HTTPS: falling back to HTTP would silently lose every event
		}
		srv.TLSConfig = certs.TLSConfig()
	} else {
		log.Warn("TLS_DISABLED=true: serving plain HTTP, the Kubernetes API server cannot call this endpoint")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dispatchCtx, stopDispatch := context.WithCancel(context.Background())
	dispatchDone := make(chan struct{})
	go func() { dispatcher.Run(dispatchCtx); close(dispatchDone) }()

	serveErr := make(chan error, 1)
	go func() {
		if cfg.TLSDisabled {
			serveErr <- srv.ListenAndServe()
		} else {
			serveErr <- srv.ListenAndServeTLS("", "")
		}
	}()
	ready.Store(true)
	log.Info("listening", "addr", cfg.ListenAddr)

	select {
	case err := <-serveErr:
		stopDispatch()
		<-dispatchDone
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	ready.Store(false)
	time.Sleep(3 * time.Second) // let endpoints drop this pod before closing the listener
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("http shutdown", "error", err)
	}
	stopDispatch()
	select {
	case <-dispatchDone:
	case <-shutdownCtx.Done():
		log.Warn("pending notifications abandoned at shutdown")
	}
	return nil
}

func newNotifier(cfg config.Config) notifier.Notifier {
	client := &http.Client{Timeout: cfg.NotifyTimeout}
	switch cfg.Transport {
	case config.TransportSlack:
		return &slack.Notifier{URL: cfg.WebhookURL, Client: client}
	case config.TransportDiscord:
		return &discord.Notifier{URL: cfg.WebhookURL, Client: client}
	case config.TransportTeams:
		return &teams.Notifier{URL: cfg.WebhookURL, Client: client}
	case config.TransportWebhook:
		return &webhook.Notifier{URL: cfg.WebhookURL, Client: client}
	default: // config.Load already rejected unknown transports
		return &smtp.Notifier{Cfg: cfg.SMTP}
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	level := slog.LevelInfo
	_ = level.UnmarshalText([]byte(cfg.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}
