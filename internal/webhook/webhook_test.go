package webhook

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	authnv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/agustinlare/telltale/internal/notifier"
)

var fixed = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func newHandler(got *[]notifier.Event) *Handler {
	return &Handler{
		Cluster: "test",
		Filter: Filter{
			ExcludedNamespaces:        []string{"kube-system", "openshift"},
			ExcludedNamespacePrefixes: []string{"openshift-"},
		},
		Enqueue: func(e notifier.Event) bool { *got = append(*got, e); return true },
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:     func() time.Time { return fixed },
	}
}

func oldObject(t *testing.T, meta string) runtime.RawExtension {
	t.Helper()
	return runtime.RawExtension{Raw: []byte(`{"apiVersion":"v1","kind":"X","metadata":` + meta + `}`)}
}

func nsDelete(name string) *admissionv1.AdmissionRequest {
	return &admissionv1.AdmissionRequest{
		UID: "uid-1", Operation: admissionv1.Delete, Name: name,
		Kind:     metav1.GroupVersionKind{Version: "v1", Kind: "Namespace"},
		UserInfo: authnv1.UserInfo{Username: "alice", Groups: []string{"devs", "system:authenticated"}},
	}
}

func TestParseEvent(t *testing.T) {
	yes := true
	terminating := `{"name":"team-a","deletionTimestamp":"2026-01-01T00:00:00Z"}`

	cases := []struct {
		name   string
		req    func() *admissionv1.AdmissionRequest
		ok     bool
		reason string
		check  func(t *testing.T, e notifier.Event)
	}{
		{"namespace delete with user and groups", func() *admissionv1.AdmissionRequest { return nsDelete("team-a") }, true, "",
			func(t *testing.T, e notifier.Event) {
				if e.Kind != "Namespace" || e.Name != "team-a" || e.Namespace != "" || e.Username != "alice" ||
					len(e.Groups) != 2 || e.Cluster != "test" || !e.Time.Equal(fixed) {
					t.Errorf("event: %+v", e)
				}
			}},
		{"argocd application keeps its namespace", func() *admissionv1.AdmissionRequest {
			return &admissionv1.AdmissionRequest{
				Operation: admissionv1.Delete, Name: "web", Namespace: "openshift-gitops",
				Kind:     metav1.GroupVersionKind{Group: "argoproj.io", Version: "v1alpha1", Kind: "Application"},
				UserInfo: authnv1.UserInfo{Username: "system:serviceaccount:ci:deployer", Groups: []string{"system:serviceaccounts", "system:serviceaccounts:ci"}},
			}
		}, true, "", func(t *testing.T, e notifier.Event) {
			// openshift-* exclusion applies to deleting namespaces, not to Applications living in them
			if e.Group != "argoproj.io" || e.Namespace != "openshift-gitops" || e.Username != "system:serviceaccount:ci:deployer" {
				t.Errorf("event: %+v", e)
			}
		}},
		{"name taken from oldObject", func() *admissionv1.AdmissionRequest {
			r := nsDelete("")
			r.OldObject = oldObject(t, `{"name":"from-old"}`)
			return r
		}, true, "", func(t *testing.T, e notifier.Event) {
			if e.Name != "from-old" {
				t.Errorf("name: %q", e.Name)
			}
		}},
		{"non-delete", func() *admissionv1.AdmissionRequest { r := nsDelete("a"); r.Operation = admissionv1.Update; return r }, false, "not a delete", nil},
		{"dry run", func() *admissionv1.AdmissionRequest { r := nsDelete("a"); r.DryRun = &yes; return r }, false, "dry run", nil},
		{"already terminating", func() *admissionv1.AdmissionRequest {
			r := nsDelete("team-a")
			r.UserInfo.Username = "system:serviceaccount:kube-system:namespace-controller"
			r.OldObject = oldObject(t, terminating)
			return r
		}, false, "already terminating", nil},
		{"excluded exact", func() *admissionv1.AdmissionRequest { return nsDelete("kube-system") }, false, "excluded namespace", nil},
		{"excluded openshift exact", func() *admissionv1.AdmissionRequest { return nsDelete("openshift") }, false, "excluded namespace", nil},
		{"excluded openshift prefix", func() *admissionv1.AdmissionRequest { return nsDelete("openshift-monitoring") }, false, "excluded namespace", nil},
		{"prefix must match at start", func() *admissionv1.AdmissionRequest { return nsDelete("my-openshift-lab") }, true, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []notifier.Event
			e, ok, reason := newHandler(&got).ParseEvent(tc.req())
			if ok != tc.ok || reason != tc.reason {
				t.Fatalf("ok=%v reason=%q, want ok=%v reason=%q", ok, reason, tc.ok, tc.reason)
			}
			if tc.check != nil {
				tc.check(t, e)
			}
		})
	}
}

func review(t *testing.T, req *admissionv1.AdmissionRequest) []byte {
	t.Helper()
	b, err := json.Marshal(admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{APIVersion: "admission.k8s.io/v1", Kind: "AdmissionReview"},
		Request:  req,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestServeHTTP(t *testing.T) {
	update := nsDelete("a")
	update.Operation = admissionv1.Update

	cases := []struct {
		name        string
		method      string
		contentType string
		body        []byte
		status      int
		enqueued    int
	}{
		{"delete is allowed and notified", http.MethodPost, "application/json", review(t, nsDelete("team-a")), 200, 1},
		{"charset param accepted", http.MethodPost, "application/json; charset=utf-8", review(t, nsDelete("team-a")), 200, 1},
		{"update is allowed, not notified", http.MethodPost, "application/json", review(t, update), 200, 0},
		{"excluded is allowed, not notified", http.MethodPost, "application/json", review(t, nsDelete("openshift-etcd")), 200, 0},
		{"GET rejected", http.MethodGet, "", nil, 405, 0},
		{"wrong content type", http.MethodPost, "text/plain", review(t, nsDelete("a")), 415, 0},
		{"garbage body", http.MethodPost, "application/json", []byte("{nope"), 400, 0},
		{"missing request", http.MethodPost, "application/json", []byte(`{"apiVersion":"admission.k8s.io/v1","kind":"AdmissionReview"}`), 400, 0},
		{"v1beta1 rejected", http.MethodPost, "application/json", bytes.Replace(review(t, nsDelete("a")), []byte("admission.k8s.io/v1"), []byte("admission.k8s.io/v1beta1"), 1), 400, 0},
		{"oversized body", http.MethodPost, "application/json", append([]byte(`{"apiVersion":"`), bytes.Repeat([]byte("a"), maxBodyBytes+1)...), 413, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []notifier.Event
			rec := httptest.NewRecorder()
			r := httptest.NewRequest(tc.method, "/validate", bytes.NewReader(tc.body))
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			newHandler(&got).ServeHTTP(rec, r)

			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if len(got) != tc.enqueued {
				t.Fatalf("enqueued %d, want %d", len(got), tc.enqueued)
			}
			if tc.status != 200 {
				return
			}
			assertAllowed(t, rec.Header().Get("Content-Type"), rec.Body.Bytes())
		})
	}
}

func assertAllowed(t *testing.T, contentType string, body []byte) {
	t.Helper()
	if contentType != "application/json" {
		t.Errorf("content type %q", contentType)
	}
	var resp admissionv1.AdmissionReview
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.APIVersion != "admission.k8s.io/v1" || resp.Kind != "AdmissionReview" || resp.Request != nil ||
		resp.Response == nil || !resp.Response.Allowed || resp.Response.UID != "uid-1" {
		t.Fatalf("response must echo UID and always allow: %s", body)
	}
}

// TestOverTLS exercises the handler the way the API server calls it: HTTPS POST.
func TestOverTLS(t *testing.T) {
	var got []notifier.Event
	srv := httptest.NewTLSServer(newHandler(&got))
	defer srv.Close()

	resp, err := srv.Client().Post(srv.URL+"/validate", "application/json", bytes.NewReader(review(t, nsDelete("team-a"))))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || resp.TLS == nil || len(got) != 1 {
		t.Fatalf("status=%d tls=%v enqueued=%d", resp.StatusCode, resp.TLS != nil, len(got))
	}
	assertAllowed(t, resp.Header.Get("Content-Type"), body)
	if !strings.Contains(got[0].Name, "team-a") {
		t.Fatal(got)
	}
}
