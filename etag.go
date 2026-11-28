package condreq

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// ErrInvalidETag is returned when an entity-tag cannot be parsed.
var ErrInvalidETag = errors.New("condreq: invalid entity-tag")

// ETag is an entity-tag as defined by RFC 9110 §8.8.3.
//
// Tag holds the opaque-tag without the surrounding double quotes. The zero
// value (empty Tag, not weak) means "no entity-tag".
type ETag struct {
	Tag  string
	Weak bool
}

// Strong returns a strong entity-tag with the given opaque value.
func Strong(tag string) ETag { return ETag{Tag: tag} }

// Weak returns a weak entity-tag with the given opaque value.
func Weak(tag string) ETag { return ETag{Tag: tag, Weak: true} }

// IsZero reports whether e is the zero value (no entity-tag).
func (e ETag) IsZero() bool { return e.Tag == "" && !e.Weak }

// String formats e for use in an ETag header field, e.g. `"abc"` or
// `W/"abc"`. The zero ETag formats as the empty string.
func (e ETag) String() string {
	if e.IsZero() {
		return ""
	}
	if e.Weak {
		return `W/"` + e.Tag + `"`
	}
	return `"` + e.Tag + `"`
}

// StrongMatch reports whether a and b match using the strong comparison
// function: both must be strong and their opaque-tags identical.
func StrongMatch(a, b ETag) bool {
	return !a.Weak && !b.Weak && a.Tag == b.Tag && !a.IsZero()
}

// WeakMatch reports whether a and b match using the weak comparison
// function: their opaque-tags are identical regardless of weakness.
func WeakMatch(a, b ETag) bool {
	return a.Tag == b.Tag && !a.IsZero() && !b.IsZero()
}

// ComputeETag returns an entity-tag derived from the SHA-256 digest of body,
// encoded with unpadded URL-safe base64. If weak is true a weak tag is
// returned.
func ComputeETag(body []byte, weak bool) ETag {
	sum := sha256.Sum256(body)
	return ETag{Tag: base64.RawURLEncoding.EncodeToString(sum[:]), Weak: weak}
}

func isETagChar(c byte) bool {
	return c == 0x21 || (c >= 0x23 && c <= 0x7E) || c >= 0x80
}

// parseOne parses a single entity-tag at the start of s and returns it with
// the remaining input.
func parseOne(s string) (ETag, string, error) {
	var e ETag
	if strings.HasPrefix(s, "W/") {
		e.Weak = true
		s = s[2:]
	}
	if len(s) < 2 || s[0] != '"' {
		return ETag{}, "", ErrInvalidETag
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			e.Tag = s[1:i]
			return e, s[i+1:], nil
		}
		if !isETagChar(c) {
			return ETag{}, "", ErrInvalidETag
		}
	}
	return ETag{}, "", ErrInvalidETag
}

// ParseETag parses a single entity-tag such as `"abc"` or `W/"abc"`.
// Surrounding optional whitespace is ignored.
func ParseETag(s string) (ETag, error) {
	e, rest, err := parseOne(strings.Trim(s, " \t"))
	if err != nil {
		return ETag{}, err
	}
	if rest != "" {
		return ETag{}, ErrInvalidETag
	}
	if e.IsZero() {
		// `""` is syntactically valid but indistinguishable from the zero
		// ETag ("no entity-tag"), so it is rejected.
		return ETag{}, ErrInvalidETag
	}
	return e, nil
}

// ParseETagList parses the value of an If-Match or If-None-Match header
// field: either "*" (reported via wildcard) or a comma-separated list of
// entity-tags. Empty list elements are ignored, as permitted by the #rule
// in RFC 9110 §5.6.1.
func ParseETagList(s string) (tags []ETag, wildcard bool, err error) {
	s = strings.Trim(s, " \t")
	if s == "*" {
		return nil, true, nil
	}
	for {
		s = strings.TrimLeft(s, " \t,")
		if s == "" {
			break
		}
		e, rest, perr := parseOne(s)
		if perr != nil {
			return nil, false, perr
		}
		if !e.IsZero() {
			tags = append(tags, e)
		}
		rest = strings.TrimLeft(rest, " \t")
		if rest != "" && rest[0] != ',' {
			return nil, false, ErrInvalidETag
		}
		s = rest
	}
	if len(tags) == 0 {
		return nil, false, ErrInvalidETag
	}
	return tags, false, nil
}
