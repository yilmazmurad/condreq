package condreq

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func hello(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Cache-Control", "max-age=60")
	io.WriteString(w, "hello, world")
}

func TestMiddlewareGeneratesETag(t *testing.T) {
	h := Middleware(http.HandlerFunc(hello))
	rec := serve(h, req("GET"))
	want := ComputeETag([]byte("hello, world"), false).String()
	if rec.Code != 200 || rec.Body.String() != "hello, world" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("ETag"); got != want {
		t.Fatalf("ETag = %q, want %q", got, want)
	}
	if got := rec.Header().Get("Content-Length"); got != "12" {
		t.Fatalf("Content-Length = %q", got)
	}

	rec = serve(h, req("GET", "If-None-Match", want))
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("conditional GET: got %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != want || rec.Header().Get("Cache-Control") != "max-age=60" {
		t.Fatalf("304 missing required headers: %v", rec.Header())
	}
	if rec.Header().Get("Content-Type") != "" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("304 carries representation metadata: %v", rec.Header())
	}

	rec = serve(h, req("HEAD", "If-None-Match", want))
	if rec.Code != http.StatusNotModified {
		t.Fatalf("conditional HEAD: got %d", rec.Code)
	}

	rec = serve(h, req("GET", "If-Match", `"nope"`))
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("If-Match miss: got %d", rec.Code)
	}
}

func TestMiddlewareWeak(t *testing.T) {
	h := Middleware(http.HandlerFunc(hello), WithWeakETags())
	rec := serve(h, req("GET"))
	etag := rec.Header().Get("ETag")
	if !strings.HasPrefix(etag, `W/"`) {
		t.Fatalf("ETag = %q, want weak", etag)
	}
	// A strong If-None-Match with the same opaque tag still matches (weak comparison).
	rec = serve(h, req("GET", "If-None-Match", strings.TrimPrefix(etag, "W/")))
	if rec.Code != http.StatusNotModified {
		t.Fatalf("got %d, want 304", rec.Code)
	}
}

func TestMiddlewareHandlerValidators(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		SetValidators(w, cur)
		io.WriteString(w, "body")
	}))
	rec := serve(h, req("GET"))
	if rec.Header().Get("ETag") != `"v2"` || rec.Header().Get("Last-Modified") != same {
		t.Fatalf("validators not preserved: %v", rec.Header())
	}
	rec = serve(h, req("GET", "If-None-Match", `"v2"`))
	if rec.Code != 304 || rec.Header().Get("Last-Modified") != "" {
		t.Fatalf("got %d, headers %v", rec.Code, rec.Header())
	}
	rec = serve(h, req("GET", "If-Modified-Since", after))
	if rec.Code != 304 {
		t.Fatalf("If-Modified-Since: got %d", rec.Code)
	}
	rec = serve(h, req("GET", "If-Modified-Since", before))
	if rec.Code != 200 || rec.Body.String() != "body" {
		t.Fatalf("modified: got %d %q", rec.Code, rec.Body.String())
	}
}

func TestMiddlewareInvalidHandlerHeaders(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", "not-quoted")
		w.Header().Set("Last-Modified", "garbage")
		io.WriteString(w, "x")
	}))
	rec := serve(h, req("GET", "If-None-Match", `"not-quoted"`))
	if rec.Code != 200 || rec.Header().Get("ETag") != "not-quoted" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestMiddlewareEmptyBody(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := serve(h, req("GET"))
	if rec.Code != 200 || rec.Header().Get("ETag") != ComputeETag(nil, false).String() {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestMiddlewarePassThrough(t *testing.T) {
	called := false
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "created")
	}))
	rec := serve(h, req("POST", "If-None-Match", `*`))
	if !called || rec.Code != 201 || rec.Body.String() != "created" || rec.Header().Get("ETag") != "" {
		t.Fatalf("POST not passed through: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
}

func TestMiddlewareNon200(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
		w.WriteHeader(500) // ignored, header already written
	}))
	rec := serve(h, req("GET", "If-None-Match", `*`))
	if rec.Code != 404 || rec.Header().Get("ETag") != "" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestMiddlewareInformational(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		io.WriteString(w, "ok")
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(b) != "ok" || res.Header.Get("ETag") == "" {
		t.Fatalf("got %d %q %v", res.StatusCode, b, res.Header)
	}
}

func TestMiddlewareOverflow(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "12345")
		io.WriteString(w, "67890")
		io.WriteString(w, "abc")
	}), WithMaxBufferSize(8))
	rec := serve(h, req("GET", "If-None-Match", `*`))
	if rec.Code != 200 || rec.Body.String() != "1234567890abc" || rec.Header().Get("ETag") != "" {
		t.Fatalf("got %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
}

func TestWithMaxBufferSizeDefault(t *testing.T) {
	if c := newConfig([]Option{WithMaxBufferSize(0)}); c.maxBuffer != DefaultMaxBufferSize {
		t.Fatalf("maxBuffer = %d", c.maxBuffer)
	}
}

func TestMiddlewareFlush(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "a")
		w.(http.Flusher).Flush()
		io.WriteString(w, "b")
		w.(http.Flusher).Flush()
	}))
	rec := serve(h, req("GET"))
	if !rec.Flushed || rec.Body.String() != "ab" || rec.Header().Get("ETag") != "" {
		t.Fatalf("flush: %v %q %v", rec.Flushed, rec.Body.String(), rec.Header())
	}

	// Flush before any write.
	h = Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
	}))
	rec = serve(h, req("GET"))
	if rec.Code != 200 || !rec.Flushed {
		t.Fatalf("flush-only: %d %v", rec.Code, rec.Flushed)
	}
}

type memStore struct {
	val  string
	etag ETag
}

func (m *memStore) validator(r *http.Request) (State, error) {
	if r.URL.Path == "/err" {
		return State{}, errors.New("boom")
	}
	if m.val == "" {
		return State{Missing: true}, nil
	}
	return State{ETag: m.etag}, nil
}

func (m *memStore) handler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		m.val = string(b)
		m.etag = ComputeETag(b, false)
		SetValidators(w, State{ETag: m.etag})
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		m.val = ""
		w.WriteHeader(http.StatusNoContent)
	default:
		SetValidators(w, State{ETag: m.etag})
		io.WriteString(w, m.val)
	}
}

func TestGuardLostUpdate(t *testing.T) {
	m := &memStore{}
	h := Guard(m.validator, WithRequirePreconditions())(http.HandlerFunc(m.handler))

	put := func(body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", "/doc", strings.NewReader(body))
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return serve(h, r)
	}

	if rec := put("v1"); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconditional PUT: got %d, want 428", rec.Code)
	}
	rec := put("v1", "If-None-Match", "*")
	if rec.Code != 204 {
		t.Fatalf("create: got %d", rec.Code)
	}
	e1 := rec.Header().Get("ETag")
	if rec := put("again", "If-None-Match", "*"); rec.Code != 412 {
		t.Fatalf("create over existing: got %d, want 412", rec.Code)
	}

	// Two clients read e1; first update wins, second gets 412.
	if rec := put("alice", "If-Match", e1); rec.Code != 204 {
		t.Fatalf("alice: got %d", rec.Code)
	}
	rec = put("bob", "If-Match", e1)
	if rec.Code != 412 {
		t.Fatalf("bob: got %d, want 412", rec.Code)
	}
	if rec.Header().Get("ETag") != m.etag.String() {
		t.Fatalf("412 should carry current ETag, got %q", rec.Header().Get("ETag"))
	}
	if m.val != "alice" {
		t.Fatalf("lost update: val = %q", m.val)
	}

	// Conditional GET through Guard.
	rec = serve(h, req("GET", "If-None-Match", m.etag.String()))
	if rec.Code != 304 {
		t.Fatalf("GET: got %d", rec.Code)
	}

	// DELETE requires precondition too.
	if rec := serve(h, req("DELETE")); rec.Code != 428 {
		t.Fatalf("DELETE: got %d", rec.Code)
	}
	if rec := serve(h, req("DELETE", "If-Match", m.etag.String())); rec.Code != 204 {
		t.Fatalf("DELETE: got %d", rec.Code)
	}
	if rec := serve(h, req("DELETE", "If-Match", "*")); rec.Code != 412 {
		t.Fatalf("DELETE missing: got %d", rec.Code)
	}
}

func TestGuardErrors(t *testing.T) {
	m := &memStore{}
	next := http.HandlerFunc(m.handler)

	rec := serve(Guard(m.validator)(next), httptest.NewRequest("GET", "/err", nil))
	if rec.Code != 500 {
		t.Fatalf("default error handler: got %d", rec.Code)
	}

	custom := WithErrorHandler(func(w http.ResponseWriter, _ *http.Request, err error) {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	})
	rec = serve(Guard(m.validator, custom, WithErrorHandler(nil))(next), httptest.NewRequest("GET", "/err", nil))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("custom error handler: got %d %q", rec.Code, rec.Body.String())
	}

	// Without WithRequirePreconditions unconditional writes are allowed.
	r := httptest.NewRequest("PUT", "/doc", strings.NewReader("x"))
	if rec := serve(Guard(m.validator)(next), r); rec.Code != 204 {
		t.Fatalf("unconditional PUT: got %d", rec.Code)
	}
	// PATCH and POST.
	if rec := serve(Guard(m.validator, WithRequirePreconditions())(next), req("PATCH")); rec.Code != 428 {
		t.Fatalf("PATCH: got %d", rec.Code)
	}
	if rec := serve(Guard(m.validator, WithRequirePreconditions())(next), req("POST")); rec.Code == 428 {
		t.Fatalf("POST should not require preconditions")
	}
}

func TestCheck(t *testing.T) {
	rec := httptest.NewRecorder()
	if !Check(rec, req("GET"), cur) {
		t.Fatal("Check without conditions should pass")
	}
	if rec.Header().Get("ETag") != "" {
		t.Fatal("Check must not write on success")
	}
	rec = httptest.NewRecorder()
	if Check(rec, req("GET", "If-Modified-Since", same), cur) {
		t.Fatal("Check should fail")
	}
	if rec.Code != 304 || rec.Header().Get("Last-Modified") != "" || rec.Header().Get("ETag") != `"v2"` {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
	rec = httptest.NewRecorder()
	Check(rec, req("GET", "If-Modified-Since", same), State{LastModified: lastMod})
	if rec.Header().Get("Last-Modified") != same {
		t.Fatalf("Last-Modified should be kept without ETag: %v", rec.Header())
	}
}
