// Package teams posts deletion events to Microsoft Teams as an Adaptive Card.
//
// The message envelope is accepted both by Teams Workflows ("Post to a channel when a
// webhook request is received") and by the legacy Office 365 incoming webhooks.
package teams

import (
	"context"
	"net/http"

	"github.com/agustinlare/telltale/internal/notifier"
)

// Notifier posts to a Teams Workflows (or legacy incoming) webhook.
type Notifier struct {
	URL    string
	Client *http.Client
}

// Name implements notifier.Notifier.
func (n *Notifier) Name() string { return "teams" }

// Notify implements notifier.Notifier.
func (n *Notifier) Notify(ctx context.Context, e notifier.Event) error {
	return notifier.PostJSON(ctx, n.Client, n.URL, Payload(e))
}

// Payload builds the Adaptive Card message.
func Payload(e notifier.Event) map[string]any {
	facts := []map[string]string{}
	for _, f := range e.Fields() {
		facts = append(facts, map[string]string{"title": f.Name, "value": f.Value})
	}
	return map[string]any{
		"type": "message",
		"attachments": []map[string]any{{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
				"type":    "AdaptiveCard",
				"version": "1.4",
				"body": []map[string]any{
					{"type": "TextBlock", "text": "🚨 " + e.Title(), "weight": "Bolder", "size": "Medium", "color": "Attention", "wrap": true},
					{"type": "FactSet", "facts": facts},
				},
			},
		}},
	}
}
