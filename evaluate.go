package condreq

import (
	"net/http"
	"time"
)

// State describes the current state of the target resource as known by the
// origin server, used to evaluate preconditions.
type State struct {
	// ETag is the current entity-tag of the selected representation. The
	// zero value means the resource has no entity-tag.
	ETag ETag
	// LastModified is the modification date of the selected representation.
	// The zero value means no modification date is available.
	LastModified time.Time
	// Missing reports that the target resource has no current
	// representation (e.g. it does not exist yet). If-Match then always
	// fails and "If-None-Match: *" succeeds.
	Missing bool
}

// Result is the outcome of evaluating the preconditions of a request.
type Result int

const (
	// Proceed means all preconditions passed (or none were present) and the
	// request should be handled normally.
	Proceed Result = iota
	// NotModified means the server should respond 304 Not Modified.
	NotModified
	// PreconditionFailed means the server should respond 412 Precondition
	// Failed.
	PreconditionFailed
)

// String returns a human readable name for r.
func (r Result) String() string {
	switch r {
	case Proceed:
		return "Proceed"
	case NotModified:
		return "NotModified"
	case PreconditionFailed:
		return "PreconditionFailed"
	}
	return "Result(?)"
}

// StatusCode returns the HTTP status code associated with r, or 0 for
// Proceed.
func (r Result) StatusCode() int {
	switch r {
	case NotModified:
		return http.StatusNotModified
	case PreconditionFailed:
		return http.StatusPreconditionFailed
	}
	return 0
}

func isSafeRead(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// singleDate returns the parsed date of a header field that must have
// exactly one member; ok is false if absent, repeated or invalid.
func singleDate(h http.Header, key string) (time.Time, bool) {
	vals := h.Values(key)
	if len(vals) != 1 {
		return time.Time{}, false
	}
	t, err := ParseHTTPDate(vals[0])
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func joined(h http.Header, key string) (string, bool) {
	vals := h.Values(key)
	if len(vals) == 0 {
		return "", false
	}
	s := vals[0]
	for _, v := range vals[1:] {
		s += "," + v
	}
	return s, true
}

// ifMatch evaluates If-Match (RFC 9110 §13.1.1) using strong comparison.
func ifMatch(value string, s State) bool {
	tags, wildcard, err := ParseETagList(value)
	if err != nil {
		return false
	}
	if s.Missing {
		return false
	}
	if wildcard {
		return true
	}
	for _, t := range tags {
		if StrongMatch(t, s.ETag) {
			return true
		}
	}
	return false
}

// ifNoneMatch evaluates If-None-Match (RFC 9110 §13.1.2) using weak
// comparison. It returns true when the condition holds (no match).
func ifNoneMatch(value string, s State) bool {
	tags, wildcard, err := ParseETagList(value)
	if err != nil {
		return true
	}
	if wildcard {
		return s.Missing
	}
	if s.Missing {
		return true
	}
	for _, t := range tags {
		if WeakMatch(t, s.ETag) {
			return false
		}
	}
	return true
}

// Evaluate evaluates the conditional header fields of r against the
// resource state s, following the precedence defined in RFC 9110 §13.2.2:
//
//  1. If-Match present: if false, 412.
//  2. Otherwise, If-Unmodified-Since present: if false, 412.
//  3. If-None-Match present: if false, 304 for GET/HEAD, else 412.
//  4. Otherwise, for GET/HEAD, If-Modified-Since present: if false, 304.
//
// Callers should only act on the result when the response would otherwise
// have been 2xx (or 412); see RFC 9110 §13.2.1.
func Evaluate(r *http.Request, s State) Result {
	h := r.Header
	lm := s.LastModified.Truncate(time.Second)

	// Step 1 & 2.
	if v, ok := joined(h, "If-Match"); ok {
		if !ifMatch(v, s) {
			return PreconditionFailed
		}
	} else if t, ok := singleDate(h, "If-Unmodified-Since"); ok && !s.LastModified.IsZero() {
		if lm.After(t) {
			return PreconditionFailed
		}
	}

	// Step 3 & 4.
	if v, ok := joined(h, "If-None-Match"); ok {
		if !ifNoneMatch(v, s) {
			if isSafeRead(r.Method) {
				return NotModified
			}
			return PreconditionFailed
		}
	} else if isSafeRead(r.Method) && !s.Missing {
		if t, ok := singleDate(h, "If-Modified-Since"); ok && !s.LastModified.IsZero() {
			if !lm.After(t) {
				return NotModified
			}
		}
	}
	return Proceed
}

// IfRange evaluates an If-Range header field (RFC 9110 §13.1.5). It returns
// true when a Range header should be honored: either If-Range is absent, or
// it matches the current state (strong ETag comparison, or an exact
// Last-Modified date match). A weak current ETag never matches.
func IfRange(r *http.Request, s State) bool {
	v := r.Header.Get("If-Range")
	if v == "" {
		return true
	}
	if s.Missing {
		return false
	}
	if e, err := ParseETag(v); err == nil {
		return StrongMatch(e, s.ETag)
	}
	t, err := ParseHTTPDate(v)
	if err != nil || s.LastModified.IsZero() {
		return false
	}
	return s.LastModified.Truncate(time.Second).Equal(t)
}

// HasPreconditions reports whether r carries If-Match, If-Unmodified-Since
// or If-None-Match, i.e. whether a state-changing request is conditional in
// a way that prevents lost updates ("If-None-Match: *" prevents
// accidentally overwriting a resource on create).
func HasPreconditions(r *http.Request) bool {
	h := r.Header
	return len(h.Values("If-Match")) > 0 ||
		len(h.Values("If-Unmodified-Since")) > 0 ||
		len(h.Values("If-None-Match")) > 0
}
