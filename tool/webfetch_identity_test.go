package tool

import (
	"net/http"
	"strings"
	"testing"
)

// Onda 4.1 (ARTEX side): identity hooks on WebFetchConfig. The precedence
// contract pinned here is what lets a caller give one coherent identity per
// target session while origin rules stay decidable per URL.

func newIDReq(url string) *http.Request {
	r, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		panic(err)
	}
	return r
}

func TestApplyFetchIdentityPrecedenceChain(t *testing.T) {
	// Default: untouched config keeps the historical wire identity.
	r := newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{}, r)
	if got := r.Header.Get("User-Agent"); got != fetchDefaultUserAgent {
		t.Fatalf("default UA = %q, want %q", got, fetchDefaultUserAgent)
	}

	// Static UserAgent overrides the default.
	r = newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{UserAgent: "ARTEX-Assessment/1.0"}, r)
	if got := r.Header.Get("User-Agent"); got != "ARTEX-Assessment/1.0" {
		t.Fatalf("static UA = %q, want the configured one", got)
	}

	// UAFunc beats the static field when it returns non-empty...
	r = newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{
		UserAgent: "static-ua",
		UAFunc:    func(*http.Request) string { return "per-request-ua" },
	}, r)
	if got := r.Header.Get("User-Agent"); got != "per-request-ua" {
		t.Fatalf("UAFunc UA = %q, want per-request-ua", got)
	}

	// ...and falls back when it returns blank (whitespace included).
	r = newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{
		UserAgent: "static-ua",
		UAFunc:    func(*http.Request) string { return "   " },
	}, r)
	if got := r.Header.Get("User-Agent"); got != "static-ua" {
		t.Fatalf("blank UAFunc must fall back, got %q", got)
	}
}

func TestApplyFetchIdentityHeadersOrdering(t *testing.T) {
	r := newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{
		UserAgent: "assessment-ua",
		Headers:   map[string]string{"X-Engagement-Ref": "eng-42"},
	}, r)
	if got := r.Header.Get("User-Agent"); got != "assessment-ua" {
		t.Fatalf("UA = %q, want assessment-ua", got)
	}
	if got := r.Header.Get("X-Engagement-Ref"); got != "eng-42" {
		t.Fatalf("pinned header = %q, want eng-42", got)
	}

	// HeadersFunc runs last and may override the static map.
	r = newIDReq("https://x.example/p")
	applyFetchIdentity(WebFetchConfig{
		Headers:     map[string]string{"X-Tenant": "a", "X-Keep": "yes"},
		HeadersFunc: func(*http.Request) map[string]string { return map[string]string{"X-Tenant": "b"} },
	}, r)
	if got := r.Header.Get("X-Tenant"); got != "b" {
		t.Fatalf("HeadersFunc must override, X-Tenant = %q", got)
	}
	if got := r.Header.Get("X-Keep"); got != "yes" {
		t.Fatalf("non-overridden header lost: X-Keep = %q", got)
	}
}

func TestApplyFetchIdentityUAFuncSeesTheRequest(t *testing.T) {
	// The per-URL decision hook is what preserves origin-scoped identities:
	// in-scope URLs get the assessment UA, everything else the default.
	cfg := WebFetchConfig{UAFunc: func(req *http.Request) string {
		if strings.HasPrefix(req.URL.Hostname(), "target") {
			return "ARTEX-Assessment/1.0 (engagement=ref)"
		}
		return ""
	}}
	in := newIDReq("https://target.example/p")
	applyFetchIdentity(cfg, in)
	if got := in.Header.Get("User-Agent"); !strings.Contains(got, "engagement=ref") {
		t.Fatalf("in-scope UA = %q, want the assessment identity", got)
	}
	out := newIDReq("https://elsewhere.example/p")
	applyFetchIdentity(cfg, out)
	if got := out.Header.Get("User-Agent"); got != fetchDefaultUserAgent {
		t.Fatalf("out-of-scope UA = %q, want the default fallback", got)
	}
}
