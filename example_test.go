package condreq_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/yilmazmurad/condreq"
)

func ExampleMiddleware() {
	h := condreq.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	etag := rec.Header().Get("ETag")
	fmt.Println(rec.Code, rec.Body.String())

	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	fmt.Println(rec.Code, rec.Body.Len())
	// Output:
	// 200 hello
	// 304 0
}

func ExampleGuard() {
	doc, version := "draft", 1
	validator := func(r *http.Request) (condreq.State, error) {
		return condreq.State{ETag: condreq.Strong(fmt.Sprint(version))}, nil
	}
	h := condreq.Guard(validator, condreq.WithRequirePreconditions())(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			doc, version = string(b), version+1
			w.WriteHeader(http.StatusNoContent)
		}))

	put := func(body, ifMatch string) int {
		r := httptest.NewRequest("PUT", "/doc", strings.NewReader(body))
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	fmt.Println(put("x", ""))        // no If-Match
	fmt.Println(put("alice", `"1"`)) // fresh
	fmt.Println(put("bob", `"1"`))   // stale
	fmt.Println(doc)
	// Output:
	// 428
	// 204
	// 412
	// alice
}

func ExampleCheck() {
	state := condreq.State{
		ETag:         condreq.Strong("abc"),
		LastModified: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-Modified-Since", "Sat, 28 Nov 2026 12:00:00 GMT")
	rec := httptest.NewRecorder()
	if condreq.Check(rec, r, state) {
		fmt.Println("serve body")
	}
	fmt.Println(rec.Code, rec.Header().Get("ETag"))
	// Output: 304 "abc"
}

func ExampleEvaluate() {
	state := condreq.State{ETag: condreq.Strong("v2")}
	r := httptest.NewRequest("DELETE", "/item/1", nil)
	r.Header.Set("If-Match", `"v1"`)
	fmt.Println(condreq.Evaluate(r, state))
	// Output: PreconditionFailed
}

func ExampleParseETagList() {
	tags, wildcard, err := condreq.ParseETagList(`"a", W/"b"`)
	fmt.Println(tags, wildcard, err)
	// Output: ["a" W/"b"] false <nil>
}

func ExampleWeakMatch() {
	a, b := condreq.Weak("1"), condreq.Strong("1")
	fmt.Println(condreq.WeakMatch(a, b), condreq.StrongMatch(a, b))
	// Output: true false
}

func ExampleParseHTTPDate() {
	t, _ := condreq.ParseHTTPDate("Sunday, 06-Nov-94 08:49:37 GMT")
	fmt.Println(condreq.FormatHTTPDate(t))
	// Output: Sun, 06 Nov 1994 08:49:37 GMT
}

func ExampleComputeETag() {
	fmt.Println(condreq.ComputeETag([]byte("hello"), true))
	// Output: W/"LPJNul-wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ"
}
