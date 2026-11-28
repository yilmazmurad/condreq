package condreq

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

var (
	lastMod = time.Date(2026, time.November, 28, 12, 0, 0, 500, time.UTC)
	before  = FormatHTTPDate(lastMod.Add(-time.Hour))
	same    = FormatHTTPDate(lastMod)
	after   = FormatHTTPDate(lastMod.Add(time.Hour))
	cur     = State{ETag: Strong("v2"), LastModified: lastMod}
	curWeak = State{ETag: Weak("v2"), LastModified: lastMod}
	missing = State{Missing: true}
	noVal   = State{}
)

func req(method string, hdr ...string) *http.Request {
	r := httptest.NewRequest(method, "/", nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Add(hdr[i], hdr[i+1])
	}
	return r
}

func TestEvaluate(t *testing.T) {
	tests := []struct {
		name string
		r    *http.Request
		s    State
		want Result
	}{
		{"no headers", req("GET"), cur, Proceed},

		// If-Match (strong comparison).
		{"if-match hit", req("PUT", "If-Match", `"v2"`), cur, Proceed},
		{"if-match list hit", req("PUT", "If-Match", `"v1", "v2"`), cur, Proceed},
		{"if-match multi-line hit", req("PUT", "If-Match", `"v1"`, "If-Match", `"v2"`), cur, Proceed},
		{"if-match miss", req("PUT", "If-Match", `"v1"`), cur, PreconditionFailed},
		{"if-match weak request", req("PUT", "If-Match", `W/"v2"`), cur, PreconditionFailed},
		{"if-match weak current", req("PUT", "If-Match", `"v2"`), curWeak, PreconditionFailed},
		{"if-match star exists", req("PUT", "If-Match", `*`), cur, Proceed},
		{"if-match star missing", req("PUT", "If-Match", `*`), missing, PreconditionFailed},
		{"if-match missing", req("PUT", "If-Match", `"v2"`), missing, PreconditionFailed},
		{"if-match invalid", req("PUT", "If-Match", `v2`), cur, PreconditionFailed},
		{"if-match GET miss", req("GET", "If-Match", `"v1"`), cur, PreconditionFailed},
		{"if-match no etag", req("PUT", "If-Match", `"v2"`), noVal, PreconditionFailed},

		// If-Unmodified-Since.
		{"ius unmodified", req("PUT", "If-Unmodified-Since", same), cur, Proceed},
		{"ius later", req("PUT", "If-Unmodified-Since", after), cur, Proceed},
		{"ius modified", req("PUT", "If-Unmodified-Since", before), cur, PreconditionFailed},
		{"ius invalid ignored", req("PUT", "If-Unmodified-Since", "garbage"), cur, Proceed},
		{"ius multiple ignored", req("PUT", "If-Unmodified-Since", before, "If-Unmodified-Since", before), cur, Proceed},
		{"ius no lastmod ignored", req("PUT", "If-Unmodified-Since", before), noVal, Proceed},
		{"if-match overrides ius", req("PUT", "If-Match", `"v2"`, "If-Unmodified-Since", before), cur, Proceed},

		// If-None-Match (weak comparison).
		{"inm GET hit", req("GET", "If-None-Match", `"v2"`), cur, NotModified},
		{"inm HEAD hit", req("HEAD", "If-None-Match", `"v2"`), cur, NotModified},
		{"inm weak hit", req("GET", "If-None-Match", `W/"v2"`), cur, NotModified},
		{"inm weak current hit", req("GET", "If-None-Match", `"v2"`), curWeak, NotModified},
		{"inm list hit", req("GET", "If-None-Match", `"a", W/"v2"`), cur, NotModified},
		{"inm miss", req("GET", "If-None-Match", `"v1"`), cur, Proceed},
		{"inm star exists GET", req("GET", "If-None-Match", `*`), cur, NotModified},
		{"inm star exists PUT", req("PUT", "If-None-Match", `*`), cur, PreconditionFailed},
		{"inm star missing PUT", req("PUT", "If-None-Match", `*`), missing, Proceed},
		{"inm missing", req("GET", "If-None-Match", `"v2"`), missing, Proceed},
		{"inm POST hit", req("POST", "If-None-Match", `"v2"`), cur, PreconditionFailed},
		{"inm DELETE hit", req("DELETE", "If-None-Match", `W/"v2"`), cur, PreconditionFailed},
		{"inm invalid ignored", req("GET", "If-None-Match", `v2`), cur, Proceed},
		{"inm overrides ims", req("GET", "If-None-Match", `"v1"`, "If-Modified-Since", after), cur, Proceed},

		// If-Modified-Since.
		{"ims not modified same", req("GET", "If-Modified-Since", same), cur, NotModified},
		{"ims not modified later", req("GET", "If-Modified-Since", after), cur, NotModified},
		{"ims modified", req("GET", "If-Modified-Since", before), cur, Proceed},
		{"ims HEAD", req("HEAD", "If-Modified-Since", same), cur, NotModified},
		{"ims PUT ignored", req("PUT", "If-Modified-Since", same), cur, Proceed},
		{"ims invalid ignored", req("GET", "If-Modified-Since", "nope"), cur, Proceed},
		{"ims no lastmod", req("GET", "If-Modified-Since", same), noVal, Proceed},
		{"ims missing", req("GET", "If-Modified-Since", same), missing, Proceed},

		// Precedence: step 1/2 before step 3/4.
		{"if-match fail beats inm", req("GET", "If-Match", `"x"`, "If-None-Match", `"v2"`), cur, PreconditionFailed},
		{"if-match pass then inm", req("GET", "If-Match", `"v2"`, "If-None-Match", `"v2"`), cur, NotModified},
		{"ius fail beats ims", req("GET", "If-Unmodified-Since", before, "If-Modified-Since", after), cur, PreconditionFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Evaluate(tt.r, tt.s); got != tt.want {
				t.Fatalf("Evaluate = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResult(t *testing.T) {
	tests := []struct {
		r      Result
		s      string
		status int
	}{
		{Proceed, "Proceed", 0},
		{NotModified, "NotModified", 304},
		{PreconditionFailed, "PreconditionFailed", 412},
		{Result(42), "Result(?)", 0},
	}
	for _, tt := range tests {
		if tt.r.String() != tt.s || tt.r.StatusCode() != tt.status {
			t.Errorf("%d: got %q/%d, want %q/%d", int(tt.r), tt.r.String(), tt.r.StatusCode(), tt.s, tt.status)
		}
	}
}

func TestIfRange(t *testing.T) {
	tests := []struct {
		name string
		r    *http.Request
		s    State
		want bool
	}{
		{"absent", req("GET"), cur, true},
		{"strong match", req("GET", "If-Range", `"v2"`), cur, true},
		{"strong miss", req("GET", "If-Range", `"v1"`), cur, false},
		{"weak current", req("GET", "If-Range", `"v2"`), curWeak, false},
		{"weak request", req("GET", "If-Range", `W/"v2"`), cur, false},
		{"date match", req("GET", "If-Range", same), cur, true},
		{"date miss", req("GET", "If-Range", before), cur, false},
		{"date no lastmod", req("GET", "If-Range", same), noVal, false},
		{"garbage", req("GET", "If-Range", "garbage"), cur, false},
		{"missing", req("GET", "If-Range", `"v2"`), missing, false},
	}
	for _, tt := range tests {
		if got := IfRange(tt.r, tt.s); got != tt.want {
			t.Errorf("%s: IfRange = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestHasPreconditions(t *testing.T) {
	tests := []struct {
		r    *http.Request
		want bool
	}{
		{req("PUT"), false},
		{req("PUT", "If-Modified-Since", same), false},
		{req("PUT", "If-Match", `"a"`), true},
		{req("PUT", "If-Unmodified-Since", same), true},
		{req("PUT", "If-None-Match", `*`), true},
	}
	for i, tt := range tests {
		if got := HasPreconditions(tt.r); got != tt.want {
			t.Errorf("%d: HasPreconditions = %v, want %v", i, got, tt.want)
		}
	}
}
