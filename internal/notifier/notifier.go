// Package notifier defines the deletion event, the Notifier contract and the async dispatcher.
package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Event describes one deletion captured at admission time.
type Event struct {
	Cluster   string
	Kind      string // e.g. Namespace, Application
	Group     string // API group, empty for core
	Namespace string // empty for cluster-scoped resources
	Name      string
	Username  string
	Groups    []string
	Time      time.Time
}

// Notifier delivers an Event to one destination.
type Notifier interface {
	Name() string
	Notify(ctx context.Context, e Event) error
}

// Field is a label/value pair rendered by every transport.
type Field struct{ Name, Value string }

// Title is the one-line summary shared by all transports.
func (e Event) Title() string {
	return fmt.Sprintf("%s %q deleted", e.Kind, e.Name)
}

// Fields returns the event details in display order.
func (e Event) Fields() []Field {
	f := []Field{{"Cluster", e.Cluster}, {"Type", e.Kind}}
	if e.Namespace != "" {
		f = append(f, Field{"Namespace", e.Namespace})
	}
	return append(f,
		Field{"Name", e.Name},
		Field{"Deleted by", e.Username},
		Field{"Groups", strings.Join(e.Groups, ", ")},
		Field{"Date/Time", e.Time.UTC().Format(time.RFC3339)},
	)
}

// Key identifies the deleted object, used for deduplication.
func (e Event) Key() string {
	return e.Group + "/" + e.Kind + "/" + e.Namespace + "/" + e.Name
}

// PostJSON sends payload to rawURL and fails on non-2xx responses.
// Errors never contain the URL, because chat webhook URLs embed their credential.
func PostJSON(ctx context.Context, client *http.Client, rawURL string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("build request: invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop "Post <url>:" prefix
		}
		return fmt.Errorf("send request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // allow connection reuse
	return nil
}
