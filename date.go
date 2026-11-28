package condreq

import (
	"net/http"
	"strings"
	"time"
)

// ParseHTTPDate parses an HTTP-date in any of the three formats a recipient
// must accept per RFC 9110 §5.6.7: IMF-fixdate, obsolete RFC 850 and ANSI C
// asctime(). The result is in UTC.
func ParseHTTPDate(s string) (time.Time, error) {
	t, err := http.ParseTime(strings.Trim(s, " \t"))
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// FormatHTTPDate formats t as an IMF-fixdate, the preferred HTTP-date
// format.
func FormatHTTPDate(t time.Time) string {
	return t.UTC().Format(http.TimeFormat)
}
