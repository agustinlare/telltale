package config

import (
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaultsMail(t *testing.T) {
	c, err := Load(envMap(map[string]string{"EMAIL_TO": "a@x.io, b@x.io"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Transport != TransportMail || len(c.SMTP.To) != 2 || c.SMTP.To[1] != "b@x.io" {
		t.Fatalf("unexpected config: %+v", c)
	}
	if c.DedupWindow != 60*time.Second || c.QueueSize != 100 || c.TLSDisabled {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.ExcludedNamespacePrefixes[0] != "openshift-" {
		t.Fatalf("prefixes: %v", c.ExcludedNamespacePrefixes)
	}
}

func TestLoadErrors(t *testing.T) {
	secret := "https://hooks.example.com/SECRET-TOKEN"
	cases := map[string]map[string]string{
		"unknown transport":   {"TRANSPORT_TYPE": "pigeon"},
		"mail without to":     {"TRANSPORT_TYPE": "mail"},
		"half smtp auth":      {"EMAIL_TO": "a@x.io", "SMTP_USER": "u"},
		"slack without url":   {"TRANSPORT_TYPE": "slack"},
		"teams bad scheme":    {"TRANSPORT_TYPE": "teams", "WEBHOOK_URL": "ftp://x/SECRET-TOKEN"},
		"bad duration":        {"EMAIL_TO": "a@x.io", "DEDUP_WINDOW": "soon"},
		"bad queue":           {"EMAIL_TO": "a@x.io", "QUEUE_SIZE": "0"},
		"bad log format":      {"EMAIL_TO": "a@x.io", "LOG_FORMAT": "xml"},
		"discord url no host": {"TRANSPORT_TYPE": "discord", "WEBHOOK_URL": "https://"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(envMap(env))
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "SECRET-TOKEN") {
				t.Fatalf("error leaks webhook URL: %v", err)
			}
		})
	}
	if _, err := Load(envMap(map[string]string{"TRANSPORT_TYPE": "Slack", "WEBHOOK_URL": secret})); err != nil {
		t.Fatalf("valid slack config rejected: %v", err)
	}
}
