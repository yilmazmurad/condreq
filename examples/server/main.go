// Command server is a runnable demo of condreq: a tiny in-memory document
// store with automatic ETags for reads and lost-update protection for writes.
//
//	go run ./examples/server
//
//	curl -i localhost:8080/hello
//	curl -i -H 'If-None-Match: <etag>' localhost:8080/hello           # 304
//	curl -i -X PUT -d first  -H 'If-None-Match: *' localhost:8080/docs/a   # create
//	curl -i -X PUT -d second -H 'If-Match: <etag>' localhost:8080/docs/a   # update
//	curl -i -X PUT -d third  -H 'If-Match: <old etag>' localhost:8080/docs/a # 412
//	curl -i -X PUT -d nope localhost:8080/docs/a                           # 428
package main

import (
	"flag"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/yilmazmurad/condreq"
)

type doc struct {
	body    []byte
	etag    condreq.ETag
	updated time.Time
}

type store struct {
	mu   sync.Mutex
	docs map[string]doc
}

// serveDoc evaluates preconditions and applies the change while holding the
// lock, so check-and-update is atomic (no race between two writers).
func (s *store) serveDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !condreq.HasPreconditions(r) {
		http.Error(w, "use If-Match or If-None-Match: *", http.StatusPreconditionRequired)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	state := condreq.State{Missing: true}
	if d, ok := s.docs[id]; ok {
		state = condreq.State{ETag: d.etag, LastModified: d.updated}
	}
	if !condreq.Check(w, r, state) {
		return // 304 or 412 already written
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		d, ok := s.docs[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		condreq.SetValidators(w, condreq.State{ETag: d.etag, LastModified: d.updated})
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(d.body)
	case http.MethodPut:
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, existed := s.docs[id]
		d := doc{body: b, etag: condreq.ComputeETag(b, false), updated: time.Now()}
		s.docs[id] = d
		condreq.SetValidators(w, condreq.State{ETag: d.etag, LastModified: d.updated})
		if existed {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	case http.MethodDelete:
		delete(s.docs, id)
		w.WriteHeader(http.StatusNoContent)
	}
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	s := &store{docs: map[string]doc{}}
	mux := http.NewServeMux()

	// Automatic SHA-256 ETags + 304 handling for a dynamic GET endpoint.
	mux.Handle("GET /hello", condreq.Middleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			io.WriteString(w, "Merhaba, conditional requests!\n")
		})))

	// Optimistic concurrency for a document resource.
	mux.HandleFunc("GET /docs/{id}", s.serveDoc)
	mux.HandleFunc("PUT /docs/{id}", s.serveDoc)
	mux.HandleFunc("DELETE /docs/{id}", s.serveDoc)

	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
