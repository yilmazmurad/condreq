package condreq

import "net/http"

// DefaultMaxBufferSize is the default maximum response body size buffered by
// [Middleware] to compute an ETag.
const DefaultMaxBufferSize = 4 << 20

// Option configures [Middleware] and [Guard].
type Option func(*config)

type config struct {
	weak         bool
	maxBuffer    int
	requireCond  bool
	errorHandler func(http.ResponseWriter, *http.Request, error)
}

func newConfig(opts []Option) *config {
	c := &config{
		maxBuffer: DefaultMaxBufferSize,
		errorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// WithWeakETags makes [Middleware] generate weak entity-tags (W/"...")
// instead of strong ones. Use this when the response body may vary in
// semantically insignificant ways (e.g. compression applied downstream).
func WithWeakETags() Option { return func(c *config) { c.weak = true } }

// WithMaxBufferSize sets the maximum number of body bytes [Middleware] will
// buffer. Larger responses are streamed unmodified, without an ETag.
// Values <= 0 restore the default.
func WithMaxBufferSize(n int) Option {
	return func(c *config) {
		if n <= 0 {
			n = DefaultMaxBufferSize
		}
		c.maxBuffer = n
	}
}

// WithRequirePreconditions makes [Guard] reply 428 Precondition Required
// (RFC 6585 §3) to PUT, PATCH and DELETE requests that carry no
// precondition (see [HasPreconditions]), forcing clients to use optimistic
// concurrency control. "If-None-Match: *" is also accepted, so clients can
// still create resources safely.
func WithRequirePreconditions() Option { return func(c *config) { c.requireCond = true } }

// WithErrorHandler sets the function [Guard] calls when the [Validator]
// returns an error. The default replies 500 Internal Server Error.
func WithErrorHandler(fn func(http.ResponseWriter, *http.Request, error)) Option {
	return func(c *config) {
		if fn != nil {
			c.errorHandler = fn
		}
	}
}
