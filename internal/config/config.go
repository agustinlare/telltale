// Package config loads and validates TellTale's configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Supported transports.
const (
	TransportMail    = "mail"
	TransportWebhook = "webhook" // generic JSON (Discord-compatible), kept for backward compatibility
	TransportDiscord = "discord"
	TransportSlack   = "slack"
	TransportTeams   = "teams"
)

// SMTP holds mail transport settings.
type SMTP struct {
	Host     string
	Port     string
	User     string
	Password string
	From     string
	To       []string
}

// Config is the full runtime configuration.
type Config struct {
	ListenAddr  string
	TLSCertFile string
	TLSKeyFile  string
	// TLSDisabled serves plain HTTP. Only for local development: the API server requires HTTPS.
	TLSDisabled bool

	ClusterName string
	Transport   string
	SMTP        SMTP
	WebhookURL  string

	ExcludedNamespaces        []string
	ExcludedNamespacePrefixes []string

	DedupWindow   time.Duration
	NotifyTimeout time.Duration
	QueueSize     int

	LogLevel  string
	LogFormat string
}

// Load reads the configuration using getenv (os.Getenv in production) and validates it.
func Load(getenv func(string) string) (Config, error) {
	env := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	var errs []error
	duration := func(key, def string) time.Duration {
		d, err := time.ParseDuration(env(key, def))
		if err != nil || d < 0 {
			errs = append(errs, fmt.Errorf("%s: invalid duration %q", key, env(key, def)))
		}
		return d
	}

	c := Config{
		ListenAddr:  env("LISTEN_ADDR", ":8443"),
		TLSCertFile: env("TLS_CERT_FILE", "/certs/tls.crt"),
		TLSKeyFile:  env("TLS_KEY_FILE", "/certs/tls.key"),
		ClusterName: env("CLUSTER_NAME", ""),
		Transport:   strings.ToLower(env("TRANSPORT_TYPE", TransportMail)),
		SMTP: SMTP{
			Host:     env("SMTP_HOST", "localhost"),
			Port:     env("SMTP_PORT", "25"),
			User:     env("SMTP_USER", ""),
			Password: env("SMTP_PASSWORD", ""),
			From:     env("EMAIL_FROM", "telltale@cluster.local"),
			To:       list(env("EMAIL_TO", "")),
		},
		WebhookURL:                env("WEBHOOK_URL", ""),
		ExcludedNamespaces:        list(env("EXCLUDED_NAMESPACES", "kube-system,kube-public,kube-node-lease,default,openshift")),
		ExcludedNamespacePrefixes: list(env("EXCLUDED_NAMESPACE_PREFIXES", "openshift-")),
		DedupWindow:               duration("DEDUP_WINDOW", "60s"),
		NotifyTimeout:             duration("NOTIFY_TIMEOUT", "10s"),
		LogLevel:                  strings.ToLower(env("LOG_LEVEL", "info")),
		LogFormat:                 strings.ToLower(env("LOG_FORMAT", "json")),
	}

	var err error
	if c.TLSDisabled, err = strconv.ParseBool(env("TLS_DISABLED", "false")); err != nil {
		errs = append(errs, fmt.Errorf("TLS_DISABLED: %w", err))
	}
	if c.QueueSize, err = strconv.Atoi(env("QUEUE_SIZE", "100")); err != nil || c.QueueSize < 1 {
		errs = append(errs, fmt.Errorf("QUEUE_SIZE: must be a positive integer"))
	}
	if c.NotifyTimeout == 0 {
		errs = append(errs, errors.New("NOTIFY_TIMEOUT: must be greater than 0"))
	}

	switch c.Transport {
	case TransportMail:
		if len(c.SMTP.To) == 0 {
			errs = append(errs, errors.New("EMAIL_TO is required for transport \"mail\""))
		}
		if (c.SMTP.User == "") != (c.SMTP.Password == "") {
			errs = append(errs, errors.New("SMTP_USER and SMTP_PASSWORD must be set together"))
		}
	case TransportWebhook, TransportDiscord, TransportSlack, TransportTeams:
		u, perr := url.Parse(c.WebhookURL)
		if c.WebhookURL == "" || perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			// never echo the URL: it is a credential
			errs = append(errs, fmt.Errorf("WEBHOOK_URL must be a valid http(s) URL for transport %q", c.Transport))
		}
	default:
		errs = append(errs, fmt.Errorf("TRANSPORT_TYPE %q is not one of mail, webhook, discord, slack, teams", c.Transport))
	}

	switch c.LogFormat {
	case "json", "text":
	default:
		errs = append(errs, fmt.Errorf("LOG_FORMAT %q must be json or text", c.LogFormat))
	}

	return c, errors.Join(errs...)
}

func list(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
