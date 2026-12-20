// Package discord posts deletion events to a Discord webhook.
package discord

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/agustinlare/telltale/internal/notifier"
)

// Notifier posts to a Discord incoming webhook.
type Notifier struct {
	URL    string
	Client *http.Client
}

// Name implements notifier.Notifier.
func (n *Notifier) Name() string { return "discord" }

// Notify implements notifier.Notifier.
func (n *Notifier) Notify(ctx context.Context, e notifier.Event) error {
	return notifier.PostJSON(ctx, n.Client, n.URL, map[string]string{"content": Markdown(e)})
}

// Markdown renders e as Discord-flavoured markdown (also used by the generic webhook transport).
func Markdown(e notifier.Event) string {
	var b strings.Builder
	b.WriteString("🚨 **RESOURCE DELETED**\n")
	for _, f := range e.Fields() {
		fmt.Fprintf(&b, "\n**%s:** %s", f.Name, f.Value)
	}
	return b.String()
}
