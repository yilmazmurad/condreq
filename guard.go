package condreq

import "net/http"

// Validator reports the current [State] of the resource targeted by r. It
// is called before the protected handler runs. Return State{Missing: true}
// for resources that do not exist yet.
type Validator func(r *http.Request) (State, error)

// SetValidators sets the ETag and Last-Modified response header fields from
// s. Zero values are skipped.
func SetValidators(w http.ResponseWriter, s State) {
	h := w.Header()
	if !s.ETag.IsZero() {
		h.Set("ETag", s.ETag.String())
	}
	if !s.LastModified.IsZero() {
		h.Set("Last-Modified", FormatHTTPDate(s.LastModified))
	}
}

// Check evaluates the preconditions of r against s. If they pass it returns
// true and writes nothing. Otherwise it writes a 304 Not Modified or 412
// Precondition Failed response (including the current validators) and
// returns false; the caller must then stop handling the request.
//
// Typical lost-update prevention in a PUT handler:
//
//	cur := store.Get(id)
//	if !condreq.Check(w, r, condreq.State{ETag: cur.ETag()}) {
//		return
//	}
//	store.Put(id, newValue)
func Check(w http.ResponseWriter, r *http.Request, s State) bool {
	res := Evaluate(r, s)
	if res == Proceed {
		return true
	}
	SetValidators(w, s)
	writeConditionalFailure(w, res)
	return false
}

func isUnsafeWrite(method string) bool {
	switch method {
	case http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// Guard returns middleware that evaluates request preconditions against the
// state reported by v before calling the next handler. It is suited to any
// method, and in particular protects PUT, PATCH and DELETE from lost
// updates: a stale If-Match yields 412 and the handler is not called.
//
// With [WithRequirePreconditions], unconditional PUT/PATCH/DELETE requests
// are rejected with 428 Precondition Required.
//
// Guard performs check-then-act: the state is read before next runs. If
// concurrent writers can race between the two, call [Check] inside your
// storage transaction (or under a lock) instead, or re-verify the version
// atomically when writing (e.g. "UPDATE ... WHERE version = ?").
func Guard(v Validator, opts ...Option) func(http.Handler) http.Handler {
	cfg := newConfig(opts)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cfg.requireCond && isUnsafeWrite(r.Method) && !HasPreconditions(r) {
				http.Error(w, http.StatusText(http.StatusPreconditionRequired), http.StatusPreconditionRequired)
				return
			}
			s, err := v(r)
			if err != nil {
				cfg.errorHandler(w, r, err)
				return
			}
			if !Check(w, r, s) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
