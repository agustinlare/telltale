// Package slack posts deletion events to a Slack incoming webhook.
package slack

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/agustinlare/telltale/internal/notifier"
)

// Notifier posts to a Slack incoming webhook.
type Notifier struct {
	URL    string
	Client *http.Client
}

// Name implements notifier.Notifier.
func (n *Notifier) Name() string { return "slack" }

// Notify implements notifier.Notifier. Slack requires the "text" field.
func (n *Notifier) Notify(ctx context.Context, e notifier.Event) error {
	var b strings.Builder
	b.WriteString(":rotating_light: *RESOURCE DELETED*\n")
	for _, f := range e.Fields() {
		fmt.Fprintf(&b, "\n*%s:* %s", f.Name, escape(f.Value))
	}
	return notifier.PostJSON(ctx, n.Client, n.URL, map[string]string{"text": b.String()})
}

// escape applies Slack's mandatory mrkdwn escaping.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
