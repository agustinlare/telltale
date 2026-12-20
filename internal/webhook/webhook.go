// Package webhook implements the validating admission endpoint. It never denies a request:
// it only turns DELETE admissions into notification events.
package webhook

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/agustinlare/telltale/internal/notifier"
)

// maxBodyBytes bounds AdmissionReview size; objects are capped at ~1.5MiB by etcd.
const maxBodyBytes = 3 << 20

var admissions = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "telltale_admission_reviews_total",
	Help: "Admission reviews by kind and outcome (notified, skipped, invalid).",
}, []string{"kind", "outcome"})

// Filter decides which deletions are ignored.
type Filter struct {
	ExcludedNamespaces        []string
	ExcludedNamespacePrefixes []string
}

// excludedNamespace reports whether deleting namespace name should not notify.
func (f Filter) excludedNamespace(name string) bool {
	if slices.Contains(f.ExcludedNamespaces, name) {
		return true
	}
	for _, p := range f.ExcludedNamespacePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Handler serves POST /validate.
type Handler struct {
	Cluster string
	Filter  Filter
	Enqueue func(notifier.Event) bool
	Log     *slog.Logger
	Now     func() time.Time
}

// ParseEvent extracts a deletion event from req. When ok is false, reason says why it was skipped.
func (h *Handler) ParseEvent(req *admissionv1.AdmissionRequest) (e notifier.Event, ok bool, reason string) {
	if req.Operation != admissionv1.Delete {
		return e, false, "not a delete"
	}
	// sideEffects: NoneOnDryRun is a promise to the API server.
	if req.DryRun != nil && *req.DryRun {
		return e, false, "dry run"
	}

	var old metav1.PartialObjectMetadata
	if len(req.OldObject.Raw) > 0 {
		if err := json.Unmarshal(req.OldObject.Raw, &old); err != nil {
			h.Log.Warn("cannot decode oldObject metadata", "uid", req.UID, "error", err)
		}
	}
	// Already terminating: this is a repeated DELETE, e.g. the namespace controller's final
	// delete after finalization. The original requester was notified the first time.
	if old.DeletionTimestamp != nil {
		return e, false, "already terminating"
	}

	name := req.Name
	if name == "" {
		name = old.Name
	}
	if req.Kind.Group == "" && req.Kind.Kind == "Namespace" && h.Filter.excludedNamespace(name) {
		return e, false, "excluded namespace"
	}

	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	return notifier.Event{
		Cluster:   h.Cluster,
		Kind:      req.Kind.Kind,
		Group:     req.Kind.Group,
		Namespace: req.Namespace,
		Name:      name,
		Username:  req.UserInfo.Username,
		Groups:    req.UserInfo.Groups,
		Time:      now(),
	}, true, ""
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
		return
	}

	var review admissionv1.AdmissionReview
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&review); err != nil {
		status := http.StatusBadRequest
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			status = http.StatusRequestEntityTooLarge
		}
		admissions.WithLabelValues("", "invalid").Inc()
		http.Error(w, "invalid AdmissionReview", status)
		return
	}
	if review.APIVersion != admissionv1.SchemeGroupVersion.String() || review.Kind != "AdmissionReview" || review.Request == nil {
		admissions.WithLabelValues("", "invalid").Inc()
		http.Error(w, "expected admission.k8s.io/v1 AdmissionReview with a request", http.StatusBadRequest)
		return
	}
	req := review.Request

	if e, ok, reason := h.ParseEvent(req); ok {
		admissions.WithLabelValues(e.Kind, "notified").Inc()
		h.Log.Info("deletion detected", "uid", req.UID, "kind", e.Kind, "namespace", e.Namespace,
			"name", e.Name, "user", e.Username, "groups", e.Groups)
		h.Enqueue(e)
	} else {
		admissions.WithLabelValues(req.Kind.Kind, "skipped").Inc()
		h.Log.Debug("admission skipped", "uid", req.UID, "kind", req.Kind.Kind, "name", req.Name, "reason", reason)
	}

	review.Request = nil
	review.Response = &admissionv1.AdmissionResponse{UID: req.UID, Allowed: true}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(review); err != nil {
		h.Log.Error("write admission response", "error", err)
	}
}
