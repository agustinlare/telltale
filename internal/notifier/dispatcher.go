package notifier

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	notifications = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "telltale_notifications_total",
		Help: "Notifications by transport and result (success, error, dropped, deduplicated).",
	}, []string{"transport", "result"})
	notifyDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "telltale_notification_duration_seconds",
		Help:    "Time spent delivering a notification.",
		Buckets: prometheus.DefBuckets,
	}, []string{"transport"})
)

// Dispatcher delivers events asynchronously so admission responses never wait on a transport.
// The queue is bounded: when full, events are dropped and counted instead of piling up goroutines.
type Dispatcher struct {
	n       Notifier
	queue   chan Event
	timeout time.Duration
	window  time.Duration
	log     *slog.Logger
	now     func() time.Time

	mu   sync.Mutex
	seen map[string]time.Time
}

// NewDispatcher builds a dispatcher. window=0 disables deduplication.
func NewDispatcher(n Notifier, queueSize int, timeout, window time.Duration, log *slog.Logger) *Dispatcher {
	return &Dispatcher{
		n: n, queue: make(chan Event, queueSize), timeout: timeout, window: window,
		log: log, now: time.Now, seen: map[string]time.Time{},
	}
}

// Enqueue schedules e for delivery. It never blocks and reports whether e was queued.
func (d *Dispatcher) Enqueue(e Event) bool {
	if d.duplicate(e) {
		notifications.WithLabelValues(d.n.Name(), "deduplicated").Inc()
		d.log.Info("duplicate deletion suppressed", "key", e.Key(), "window", d.window)
		return false
	}
	select {
	case d.queue <- e:
		return true
	default:
		notifications.WithLabelValues(d.n.Name(), "dropped").Inc()
		d.log.Error("notification queue full, event dropped", "key", e.Key(), "user", e.Username)
		return false
	}
}

func (d *Dispatcher) duplicate(e Event) bool {
	if d.window <= 0 {
		return false
	}
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, t := range d.seen {
		if now.Sub(t) >= d.window {
			delete(d.seen, k)
		}
	}
	if _, ok := d.seen[e.Key()]; ok {
		return true
	}
	d.seen[e.Key()] = now
	return false
}

// Run delivers events until ctx is cancelled, then drains what is already queued.
func (d *Dispatcher) Run(ctx context.Context) {
	for {
		select {
		case e := <-d.queue:
			d.send(ctx, e)
		case <-ctx.Done():
			drainCtx := context.WithoutCancel(ctx)
			for {
				select {
				case e := <-d.queue:
					d.send(drainCtx, e)
				default:
					return
				}
			}
		}
	}
}

func (d *Dispatcher) send(parent context.Context, e Event) {
	ctx, cancel := context.WithTimeout(parent, d.timeout)
	defer cancel()
	start := time.Now()
	err := d.n.Notify(ctx, e)
	notifyDuration.WithLabelValues(d.n.Name()).Observe(time.Since(start).Seconds())
	if err != nil {
		notifications.WithLabelValues(d.n.Name(), "error").Inc()
		d.log.Error("notification failed", "transport", d.n.Name(), "key", e.Key(), "error", err)
		return
	}
	notifications.WithLabelValues(d.n.Name(), "success").Inc()
	d.log.Info("notification sent", "transport", d.n.Name(), "key", e.Key(), "user", e.Username)
}
