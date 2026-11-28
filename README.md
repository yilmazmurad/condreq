**English** | [Türkçe](README.tr.md)

# condreq

[![CI](https://github.com/yilmazmurad/condreq/actions/workflows/ci.yml/badge.svg)](https://github.com/yilmazmurad/condreq/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/yilmazmurad/condreq.svg)](https://pkg.go.dev/github.com/yilmazmurad/condreq)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A zero-dependency Go library and `net/http` middleware for **HTTP conditional requests** as defined in [RFC 9110 §13](https://www.rfc-editor.org/rfc/rfc9110#section-13): ETags, `304 Not Modified`, `412 Precondition Failed` and optimistic concurrency (lost-update prevention).

## Features

- **Automatic ETags**: `Middleware` buffers GET/HEAD responses and generates a strong (or weak) ETag from the SHA-256 of the body, then answers `304 Not Modified` when the client already has it.
- **Your own validators**: if your handler sets `ETag` / `Last-Modified` (or you use a `Validator` func), those are used instead.
- **All four preconditions**: `If-Match`, `If-Unmodified-Since`, `If-None-Match`, `If-Modified-Since`, evaluated in the exact order of [RFC 9110 §13.2.2](https://www.rfc-editor.org/rfc/rfc9110#section-13.2.2).
- **Correct comparison**: strong comparison for `If-Match` / `If-Range`, weak comparison for `If-None-Match` ([§8.8.3.2](https://www.rfc-editor.org/rfc/rfc9110#section-8.8.3.2)).
- **Wildcard `*`** and **entity-tag lists** (`"a", W/"b"`, multiple header lines, empty list elements).
- **HTTP-date parsing** of IMF-fixdate, RFC 850 and asctime formats, second-precision comparisons.
- **Lost-update prevention**: `Guard` / `Check` for PUT, PATCH, DELETE; optional `428 Precondition Required` (RFC 6585) for unconditional writes; `If-None-Match: *` for safe create.
- **Correct 304/412 responses**: keeps `ETag`, `Cache-Control`, `Vary`…, drops `Content-Type`, `Content-Length`, etc.
- `If-Range` evaluation helper, streaming-safe (`Flush` disables buffering), configurable buffer limit.
- Zero dependencies, Go 1.23+, 100% test coverage.

## Install

```sh
go get github.com/yilmazmurad/condreq
```

## Usage

### Automatic ETags for GET/HEAD

```go
mux := http.NewServeMux()
mux.Handle("GET /report", condreq.Middleware(reportHandler))
// Options: condreq.WithWeakETags(), condreq.WithMaxBufferSize(1<<20)
```

```
$ curl -i localhost:8080/report
HTTP/1.1 200 OK
Etag: "FYWQYmg6o5F-6Q-nmMs_xL7BbBNMrqecMDKoTHDqJo0"

$ curl -i -H 'If-None-Match: "FYWQYmg6o5F-6Q-nmMs_xL7BbBNMrqecMDKoTHDqJo0"' localhost:8080/report
HTTP/1.1 304 Not Modified
```

### Optimistic concurrency with `Guard`

```go
validator := func(r *http.Request) (condreq.State, error) {
	doc, err := db.Get(r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		return condreq.State{Missing: true}, nil
	}
	if err != nil {
		return condreq.State{}, err // -> 500 (see WithErrorHandler)
	}
	return condreq.State{ETag: condreq.Strong(doc.Version), LastModified: doc.UpdatedAt}, nil
}

guard := condreq.Guard(validator, condreq.WithRequirePreconditions())
mux.Handle("/docs/{id}", guard(docHandler))
```

| Request                                  | Result |
|------------------------------------------|--------|
| `PUT` without precondition               | `428 Precondition Required` |
| `PUT` + `If-Match: "<current>"`          | handler runs |
| `PUT` + `If-Match: "<stale>"`            | `412 Precondition Failed` (handler not called) |
| `PUT` + `If-None-Match: *` on existing   | `412` (no accidental overwrite) |
| `GET` + `If-None-Match: "<current>"`     | `304 Not Modified` |

> `Guard` is check-then-act. If concurrent writers may race, call `Check` inside your transaction / under a lock (see `examples/server`) or re-check the version atomically in storage.

### Inline with `Check`

```go
func put(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	defer mu.Unlock()
	cur := store[id]
	if !condreq.Check(w, r, condreq.State{ETag: cur.ETag}) {
		return // 304 or 412 already written, with current validators
	}
	// ... apply update, then condreq.SetValidators(w, newState)
}
```

### Low-level API

```go
res := condreq.Evaluate(r, condreq.State{ETag: condreq.Strong("v2")}) // Proceed | NotModified | PreconditionFailed
tags, wildcard, err := condreq.ParseETagList(`"a", W/"b"`)
condreq.StrongMatch(condreq.Weak("1"), condreq.Strong("1")) // false
condreq.WeakMatch(condreq.Weak("1"), condreq.Strong("1"))   // true
t, err := condreq.ParseHTTPDate("Sunday, 06-Nov-94 08:49:37 GMT")
ok := condreq.IfRange(r, state) // should a Range header be honored?
```

### Evaluation order (RFC 9110 §13.2.2)

1. `If-Match` present → false ⇒ **412**
2. else `If-Unmodified-Since` present (and resource has a date) → modified ⇒ **412**
3. `If-None-Match` present → matches ⇒ **304** for GET/HEAD, **412** otherwise
4. else GET/HEAD with `If-Modified-Since` → not modified ⇒ **304**
5. otherwise proceed.

## Example server

```sh
go run ./examples/server
curl -i localhost:8080/hello
curl -i -X PUT -d first  -H 'If-None-Match: *'   localhost:8080/docs/a   # 201 + ETag
curl -i -X PUT -d second -H 'If-Match: "<etag>"' localhost:8080/docs/a   # 204
curl -i -X PUT -d third  -H 'If-Match: "<old>"'  localhost:8080/docs/a   # 412
curl -i -X PUT -d nope                            localhost:8080/docs/a   # 428
```

Runnable `Example*` functions are also available on [pkg.go.dev](https://pkg.go.dev/github.com/yilmazmurad/condreq).

## Tests

```sh
go vet ./...
test -z "$(gofmt -l .)"
go test -race -cover ./...
```

## License

[MIT](LICENSE) © Murat Yılmaz
