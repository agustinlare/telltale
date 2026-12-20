package smtp

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/agustinlare/telltale/internal/config"
	"github.com/agustinlare/telltale/internal/notifier"
)

// fakeSMTP speaks just enough SMTP (no STARTTLS, no AUTH) to capture one message.
func fakeSMTP(t *testing.T) (host, port string, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var rcpts []string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 fake")
			case strings.HasPrefix(cmd, "MAIL FROM"):
				say("250 ok")
			case strings.HasPrefix(cmd, "RCPT TO"):
				rcpts = append(rcpts, strings.TrimSpace(line))
				say("250 ok")
			case cmd == "DATA":
				say("354 go ahead")
				var data strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					data.WriteString(l)
				}
				out <- strings.Join(rcpts, "|") + "\n" + data.String()
				say("250 queued")
			case cmd == "QUIT":
				say("221 bye")
				return
			default:
				say("502 unsupported")
			}
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	return h, p, out
}

func TestNotifySendsMail(t *testing.T) {
	host, port, got := fakeSMTP(t)
	n := &Notifier{Cfg: config.SMTP{Host: host, Port: port, From: "tt@x.io", To: []string{"a@x.io", "b@x.io"}}}
	e := notifier.Event{Cluster: "prod", Kind: "Namespace", Name: "payments", Username: "alice", Time: time.Now()}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := n.Notify(ctx, e); err != nil {
		t.Fatal(err)
	}
	msg := <-got
	for _, want := range []string{"<a@x.io>", "<b@x.io>", "Subject: =?utf-8?q?", "payments", "alice"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
}

func TestNotifyRequiresAuthSupport(t *testing.T) {
	host, port, _ := fakeSMTP(t)
	n := &Notifier{Cfg: config.SMTP{Host: host, Port: port, User: "u", Password: "p", From: "f@x.io", To: []string{"a@x.io"}}}
	if err := n.Notify(context.Background(), notifier.Event{}); err == nil || !strings.Contains(err.Error(), "AUTH") {
		t.Fatalf("want AUTH error, got %v", err)
	}
}

func TestMessageHeaderInjection(t *testing.T) {
	cfg := config.SMTP{From: "f@x.io\r\nBcc: evil@x.io", To: []string{"a@x.io"}}
	msg := string(Message(cfg, notifier.Event{Cluster: "c\r\nBcc: evil@x.io", Name: "n"}))
	headers, _, _ := strings.Cut(msg, "\r\n\r\n")
	if strings.Contains(headers, "\r\nBcc:") || strings.HasPrefix(headers, "Bcc:") {
		t.Fatalf("header injection:\n%s", msg)
	}
}

func TestNotifyHonoursContext(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0") // accepts but never greets
	defer func() { _ = ln.Close() }()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	n := &Notifier{Cfg: config.SMTP{Host: h, Port: p, From: "f", To: []string{"t"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := n.Notify(ctx, notifier.Event{}); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("deadline not applied to the connection")
	}
}
