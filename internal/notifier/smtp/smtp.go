// Package smtp sends deletion events by email.
package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/agustinlare/telltale/internal/config"
	"github.com/agustinlare/telltale/internal/notifier"
)

// Notifier delivers mail through an SMTP relay, using STARTTLS when the server offers it.
type Notifier struct {
	Cfg config.SMTP
	// TLSConfig overrides the STARTTLS config (tests). Nil means verify against Cfg.Host.
	TLSConfig *tls.Config
}

// Name implements notifier.Notifier.
func (n *Notifier) Name() string { return "mail" }

// Notify implements notifier.Notifier. net/smtp has no context support, so the
// context deadline is applied to the underlying connection.
func (n *Notifier) Notify(ctx context.Context, e notifier.Event) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(n.Cfg.Host, n.Cfg.Port))
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, n.Cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp handshake: %w", err)
	}
	defer func() { _ = c.Close() }()

	if ok, _ := c.Extension("STARTTLS"); ok {
		tc := n.TLSConfig
		if tc == nil {
			tc = &tls.Config{ServerName: n.Cfg.Host, MinVersion: tls.VersionTLS12}
		}
		if err := c.StartTLS(tc); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if n.Cfg.User != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("smtp server does not support AUTH")
		}
		// PlainAuth refuses to send credentials over an unencrypted non-localhost connection.
		if err := c.Auth(smtp.PlainAuth("", n.Cfg.User, n.Cfg.Password, n.Cfg.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(n.Cfg.From); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	for _, to := range n.Cfg.To {
		if err := c.Rcpt(to); err != nil {
			return fmt.Errorf("smtp RCPT TO %s: %w", to, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write(Message(n.Cfg, e)); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp end data: %w", err)
	}
	return c.Quit()
}

// Message renders the RFC 5322 message. Header values are stripped of CR/LF to
// prevent header injection, and the subject is MIME-encoded (it carries non-ASCII).
func Message(cfg config.SMTP, e notifier.Event) []byte {
	clean := strings.NewReplacer("\r", "", "\n", "").Replace
	subject := fmt.Sprintf("🚨 [%s] %s", e.Cluster, e.Title())

	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", clean(cfg.From))
	fmt.Fprintf(&b, "To: %s\r\n", clean(strings.Join(cfg.To, ", ")))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", clean(subject)))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	b.WriteString("RESOURCE DELETION NOTIFICATION\r\n\r\n")
	for _, f := range e.Fields() {
		fmt.Fprintf(&b, "%-14s %s\r\n", f.Name+":", f.Value)
	}
	b.WriteString("\r\n-- \r\nSent by TellTale.\r\n")
	return []byte(b.String())
}
