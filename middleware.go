package condreq

import (
	"bytes"
	"net/http"
	"strconv"
)

// Middleware returns a handler that adds automatic validators and
// conditional GET/HEAD support to next.
//
// For GET and HEAD requests the response is buffered (up to the configured
// maximum). If next answers 200 OK, Middleware uses the ETag header set by
// next or, if none, computes one from the SHA-256 digest of the body. Any
// Last-Modified header set by next is honored too. The request's
// preconditions are then evaluated with [Evaluate] and a 304 Not Modified or
// 412 Precondition Failed response is sent instead of the body when
// appropriate.
//
// Other methods are passed through untouched; use [Guard] or [Check] to
// protect state-changing requests.
func Middleware(next http.Handler, opts ...Option) http.Handler {
	cfg := newConfig(opts)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isSafeRead(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		bw := &bufferedWriter{w: w, max: cfg.maxBuffer}
		next.ServeHTTP(bw, r)
		bw.finish(r, cfg)
	})
}

type bufferedWriter struct {
	w           http.ResponseWriter
	max         int
	status      int
	wroteHeader bool
	passthrough bool
	buf         bytes.Buffer
}

func (b *bufferedWriter) Header() http.Header { return b.w.Header() }

func (b *bufferedWriter) WriteHeader(code int) {
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		b.w.WriteHeader(code)
		return
	}
	if b.wroteHeader {
		return
	}
	b.wroteHeader = true
	b.status = code
	if code != http.StatusOK {
		b.passthrough = true
		b.w.WriteHeader(code)
	}
}

func (b *bufferedWriter) Write(p []byte) (int, error) {
	if !b.wroteHeader {
		b.WriteHeader(http.StatusOK)
	}
	if b.passthrough {
		return b.w.Write(p)
	}
	if b.buf.Len()+len(p) > b.max {
		b.spill()
		return b.w.Write(p)
	}
	return b.buf.Write(p)
}

// Flush switches to streaming mode: buffered data is written out and no ETag
// is generated.
func (b *bufferedWriter) Flush() {
	if !b.wroteHeader {
		b.WriteHeader(http.StatusOK)
	}
	if !b.passthrough {
		b.spill()
	}
	if f, ok := b.w.(http.Flusher); ok {
		f.Flush()
	}
}

func (b *bufferedWriter) spill() {
	b.passthrough = true
	b.w.WriteHeader(b.status)
	if b.buf.Len() > 0 {
		_, _ = b.w.Write(b.buf.Bytes())
		b.buf.Reset()
	}
}

func (b *bufferedWriter) finish(r *http.Request, cfg *config) {
	if b.passthrough {
		return
	}
	h := b.w.Header()
	var s State
	if v := h.Get("ETag"); v != "" {
		if e, err := ParseETag(v); err == nil {
			s.ETag = e
		}
	} else {
		s.ETag = ComputeETag(b.buf.Bytes(), cfg.weak)
		h.Set("ETag", s.ETag.String())
	}
	if v := h.Get("Last-Modified"); v != "" {
		if t, err := ParseHTTPDate(v); err == nil {
			s.LastModified = t
		}
	}
	switch res := Evaluate(r, s); res {
	case NotModified, PreconditionFailed:
		writeConditionalFailure(b.w, res)
	default:
		if h.Get("Content-Length") == "" && h.Get("Transfer-Encoding") == "" {
			h.Set("Content-Length", strconv.Itoa(b.buf.Len()))
		}
		b.w.WriteHeader(http.StatusOK)
		_, _ = b.w.Write(b.buf.Bytes())
	}
}

// writeConditionalFailure writes a 304 or 412 response, removing
// representation metadata that must not accompany it (RFC 9110 §15.4.5).
func writeConditionalFailure(w http.ResponseWriter, res Result) {
	h := w.Header()
	h.Del("Content-Type")
	h.Del("Content-Length")
	h.Del("Content-Encoding")
	h.Del("Transfer-Encoding")
	if res == NotModified && h.Get("ETag") != "" {
		h.Del("Last-Modified")
	}
	w.WriteHeader(res.StatusCode())
}
