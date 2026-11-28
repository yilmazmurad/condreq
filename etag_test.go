package condreq

import (
	"errors"
	"reflect"
	"testing"
)

func TestETagString(t *testing.T) {
	tests := []struct {
		in   ETag
		want string
	}{
		{ETag{}, ""},
		{Strong("abc"), `"abc"`},
		{Weak("abc"), `W/"abc"`},
		{Weak(""), `W/""`},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("%#v.String() = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParseETag(t *testing.T) {
	tests := []struct {
		in      string
		want    ETag
		wantErr bool
	}{
		{`"abc"`, Strong("abc"), false},
		{` W/"abc" `, Weak("abc"), false},
		{`W/""`, Weak(""), false},
		{`"a!#~\x80"`, Strong(`a!#~\x80`), false},
		{"\"\x80\xff\"", Strong("\x80\xff"), false},
		{`""`, ETag{}, true},
		{`abc`, ETag{}, true},
		{`"abc`, ETag{}, true},
		{`"a"b`, ETag{}, true},
		{`"a b"`, ETag{}, true},
		{`w/"abc"`, ETag{}, true},
		{`W/abc`, ETag{}, true},
		{``, ETag{}, true},
		{`"`, ETag{}, true},
		{"\"a\x7fb\"", ETag{}, true},
	}
	for _, tt := range tests {
		got, err := ParseETag(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseETag(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if err != nil && !errors.Is(err, ErrInvalidETag) {
			t.Errorf("ParseETag(%q) err = %v, want ErrInvalidETag", tt.in, err)
		}
		if got != tt.want {
			t.Errorf("ParseETag(%q) = %#v, want %#v", tt.in, got, tt.want)
		}
	}
}

func TestParseETagList(t *testing.T) {
	tests := []struct {
		in       string
		want     []ETag
		wildcard bool
		wantErr  bool
	}{
		{`*`, nil, true, false},
		{` * `, nil, true, false},
		{`"a"`, []ETag{Strong("a")}, false, false},
		{`"a", W/"b" ,"c"`, []ETag{Strong("a"), Weak("b"), Strong("c")}, false, false},
		{`,"a",,  ,"b",`, []ETag{Strong("a"), Strong("b")}, false, false},
		{`"a","b,c"`, []ETag{Strong("a"), Strong("b,c")}, false, false},
		{`"", "a"`, []ETag{Strong("a")}, false, false},
		{`""`, nil, false, true},
		{``, nil, false, true},
		{` , `, nil, false, true},
		{`"a" "b"`, nil, false, true},
		{`"a", *`, nil, false, true},
		{`"a", b`, nil, false, true},
	}
	for _, tt := range tests {
		got, wc, err := ParseETagList(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseETagList(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if wc != tt.wildcard || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseETagList(%q) = %#v, %v; want %#v, %v", tt.in, got, wc, tt.want, tt.wildcard)
		}
	}
}

// Table from RFC 9110 §8.8.3.2.
func TestComparison(t *testing.T) {
	tests := []struct {
		a, b         ETag
		strong, weak bool
	}{
		{Weak("1"), Weak("1"), false, true},
		{Weak("1"), Weak("2"), false, false},
		{Weak("1"), Strong("1"), false, true},
		{Strong("1"), Strong("1"), true, true},
		{Strong("1"), Strong("2"), false, false},
		{ETag{}, ETag{}, false, false},
		{Weak(""), Weak(""), false, true},
	}
	for _, tt := range tests {
		if got := StrongMatch(tt.a, tt.b); got != tt.strong {
			t.Errorf("StrongMatch(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.strong)
		}
		if got := WeakMatch(tt.a, tt.b); got != tt.weak {
			t.Errorf("WeakMatch(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.weak)
		}
	}
}

func TestComputeETag(t *testing.T) {
	a := ComputeETag([]byte("hello"), false)
	b := ComputeETag([]byte("hello"), false)
	c := ComputeETag([]byte("hello!"), false)
	w := ComputeETag([]byte("hello"), true)
	if a != b {
		t.Fatal("ComputeETag not deterministic")
	}
	if a == c {
		t.Fatal("different bodies produced same ETag")
	}
	if a.Weak || !w.Weak || a.Tag != w.Tag {
		t.Fatalf("weak flag handling wrong: %v %v", a, w)
	}
	if len(a.Tag) != 43 {
		t.Fatalf("unexpected tag length %d", len(a.Tag))
	}
	if _, err := ParseETag(a.String()); err != nil {
		t.Fatalf("computed ETag does not round-trip: %v", err)
	}
}
