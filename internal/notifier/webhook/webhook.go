// Package webhook posts deletion events as generic JSON.
// The "content" field keeps it Discord-compatible, as in TellTale <= 0.1.
package webhook

import (
	"context"
	"net/http"
	"time"

	"github.com/agustinlare/telltale/internal/notifier"
	"github.com/agustinlare/telltale/internal/notifier/discord"
)

// Payload is the JSON document sent by the generic webhook transport.
type Payload struct {
	Content      string   `json:"content"`
	Event        string   `json:"event"`
	Cluster      string   `json:"cluster,omitempty"`
	ResourceType string   `json:"resource_type"`
	Namespace    string   `json:"namespace,omitempty"`
	ResourceName string   `json:"resource_name"`
	DeletedBy    string   `json:"deleted_by"`
	Groups       []string `json:"groups,omitempty"`
	Timestamp    string   `json:"timestamp"`
}

// Notifier posts to any HTTP endpoint accepting JSON.
type Notifier struct {
	URL    string
	Client *http.Client
}

// Name implements notifier.Notifier.
func (n *Notifier) Name() string { return "webhook" }

// Notify implements notifier.Notifier.
func (n *Notifier) Notify(ctx context.Context, e notifier.Event) error {
	return notifier.PostJSON(ctx, n.Client, n.URL, Payload{
		Content:      discord.Markdown(e),
		Event:        "resource_deleted",
		Cluster:      e.Cluster,
		ResourceType: e.Kind,
		Namespace:    e.Namespace,
		ResourceName: e.Name,
		DeletedBy:    e.Username,
		Groups:       e.Groups,
		Timestamp:    e.Time.UTC().Format(time.RFC3339),
	})
}
