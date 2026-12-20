package notifier

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeNotifier struct {
	mu     sync.Mutex
	events []Event
	block  chan struct{}
}

func (f *fakeNotifier) Name() string { return "fake" }
func (f *fakeNotifier) Notify(ctx context.Context, e Event) error {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return nil
}
func (f *fakeNotifier) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.events) }

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestDispatcherDedup(t *testing.T) {
	d := NewDispatcher(&fakeNotifier{}, 10, time.Second, time.Minute, quiet)
	now := time.Unix(0, 0)
	d.now = func() time.Time { return now }
	e := Event{Kind: "Namespace", Name: "a"}
	if !d.Enqueue(e) || d.Enqueue(e) {
		t.Fatal("second identical event inside window must be suppressed")
	}
	if !d.Enqueue(Event{Kind: "Namespace", Name: "b"}) {
		t.Fatal("different object must not be suppressed")
	}
	now = now.Add(time.Minute)
	if !d.Enqueue(e) {
		t.Fatal("event after window must be queued")
	}
}

func TestDispatcherDropsWhenFull(t *testing.T) {
	d := NewDispatcher(&fakeNotifier{}, 1, time.Second, 0, quiet)
	if !d.Enqueue(Event{Name: "a"}) {
		t.Fatal("first event must fit")
	}
	if d.Enqueue(Event{Name: "b"}) {
		t.Fatal("event beyond queue size must be dropped, not block")
	}
}

func TestDispatcherDrainsOnShutdown(t *testing.T) {
	f := &fakeNotifier{block: make(chan struct{})}
	d := NewDispatcher(f, 10, time.Second, 0, quiet)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	for _, n := range []string{"a", "b", "c"} {
		d.Enqueue(Event{Name: n})
	}
	cancel()
	close(f.block)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if f.count() != 3 {
		t.Fatalf("queued events must be delivered on shutdown, got %d", f.count())
	}
}

func TestPostJSONErrorsDoNotLeakURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()
	secretURL := srv.URL + "/hooks/SECRET-TOKEN"

	err := PostJSON(context.Background(), srv.Client(), secretURL, map[string]string{"a": "b"})
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("want status error without URL, got %v", err)
	}

	srv.Close()
	err = PostJSON(context.Background(), http.DefaultClient, secretURL, nil)
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("transport error leaks URL: %v", err)
	}
}

func TestEventFields(t *testing.T) {
	e := Event{Kind: "Application", Namespace: "argocd", Name: "web", Groups: []string{"g1", "g2"}}
	s := fieldsOf(e)
	if !strings.Contains(s, "Namespace=argocd") || !strings.Contains(s, "Groups=g1, g2") {
		t.Fatalf("fields: %s", s)
	}
	if strings.Contains(fieldsOf(Event{Kind: "Namespace", Name: "n"}), "Namespace=") {
		t.Fatal("cluster-scoped events must not render a Namespace field")
	}
}

func fieldsOf(e Event) string {
	var s []string
	for _, f := range e.Fields() {
		s = append(s, f.Name+"="+f.Value)
	}
	return strings.Join(s, ";")
}
