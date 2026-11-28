package condreq

import (
	"testing"
	"time"
)

func TestParseHTTPDate(t *testing.T) {
	want := time.Date(1994, time.November, 6, 8, 49, 37, 0, time.UTC)
	for _, in := range []string{
		"Sun, 06 Nov 1994 08:49:37 GMT",
		"Sunday, 06-Nov-94 08:49:37 GMT",
		"Sun Nov  6 08:49:37 1994",
		"  Sun, 06 Nov 1994 08:49:37 GMT ",
	} {
		got, err := ParseHTTPDate(in)
		if err != nil {
			t.Errorf("ParseHTTPDate(%q): %v", in, err)
			continue
		}
		if !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("ParseHTTPDate(%q) = %v, want %v", in, got, want)
		}
	}
	for _, in := range []string{"", "yesterday", "2024-01-01T00:00:00Z"} {
		if _, err := ParseHTTPDate(in); err == nil {
			t.Errorf("ParseHTTPDate(%q) succeeded, want error", in)
		}
	}
}

func TestFormatHTTPDate(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	in := time.Date(1994, time.November, 6, 11, 49, 37, 0, loc)
	if got, want := FormatHTTPDate(in), "Sun, 06 Nov 1994 08:49:37 GMT"; got != want {
		t.Fatalf("FormatHTTPDate = %q, want %q", got, want)
	}
}
