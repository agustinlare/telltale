package notifier_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agustinlare/telltale/internal/notifier"
	"github.com/agustinlare/telltale/internal/notifier/discord"
	"github.com/agustinlare/telltale/internal/notifier/slack"
	"github.com/agustinlare/telltale/internal/notifier/teams"
	"github.com/agustinlare/telltale/internal/notifier/webhook"
)

var event = notifier.Event{
	Cluster: "prod", Kind: "Application", Group: "argoproj.io", Namespace: "argocd",
	Name: "web<app>", Username: "system:serviceaccount:ci:deployer", Groups: []string{"system:serviceaccounts"},
	Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
}

// capture returns a server that records the last JSON body it received.
func capture(t *testing.T) (*httptest.Server, *map[string]any) {
	t.Helper()
	got := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("bad request: %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Errorf("invalid json: %s", b)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestTransports(t *testing.T) {
	cases := []struct {
		name  string
		build func(url string, c *http.Client) notifier.Notifier
		check func(t *testing.T, body map[string]any)
	}{
		{"discord", func(u string, c *http.Client) notifier.Notifier { return &discord.Notifier{URL: u, Client: c} },
			func(t *testing.T, b map[string]any) {
				if s, _ := b["content"].(string); !strings.Contains(s, "**Namespace:** argocd") {
					t.Errorf("content: %v", b)
				}
			}},
		{"slack", func(u string, c *http.Client) notifier.Notifier { return &slack.Notifier{URL: u, Client: c} },
			func(t *testing.T, b map[string]any) {
				s, _ := b["text"].(string)
				if !strings.Contains(s, "*Name:* web&lt;app&gt;") {
					t.Errorf("slack text must be escaped mrkdwn: %v", b)
				}
			}},
		{"teams", func(u string, c *http.Client) notifier.Notifier { return &teams.Notifier{URL: u, Client: c} },
			func(t *testing.T, b map[string]any) {
				att := b["attachments"].([]any)[0].(map[string]any)
				if b["type"] != "message" || att["contentType"] != "application/vnd.microsoft.card.adaptive" {
					t.Errorf("teams envelope: %v", b)
				}
			}},
		{"webhook", func(u string, c *http.Client) notifier.Notifier { return &webhook.Notifier{URL: u, Client: c} },
			func(t *testing.T, b map[string]any) {
				if b["event"] != "resource_deleted" || b["namespace"] != "argocd" || b["timestamp"] != "2026-01-02T03:04:05Z" ||
					b["deleted_by"] != event.Username || b["content"] == "" {
					t.Errorf("webhook payload: %v", b)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := capture(t)
			n := tc.build(srv.URL, srv.Client())
			if n.Name() != tc.name {
				t.Errorf("Name() = %q", n.Name())
			}
			if err := n.Notify(context.Background(), event); err != nil {
				t.Fatal(err)
			}
			tc.check(t, *got)
		})
	}
}
