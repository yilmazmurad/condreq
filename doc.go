// Package condreq implements HTTP conditional requests as specified in
// RFC 9110 §13 for net/http servers, with zero dependencies.
//
// It provides:
//
//   - Entity-tag parsing, formatting and strong/weak comparison (RFC 9110 §8.8.3).
//   - HTTP-date parsing (RFC 9110 §5.6.7).
//   - Precondition evaluation (If-Match, If-Unmodified-Since, If-None-Match,
//     If-Modified-Since) in the exact order mandated by RFC 9110 §13.2.2.
//   - A buffering [Middleware] that automatically generates ETags (SHA-256 of
//     the response body) for GET/HEAD and answers 304 Not Modified.
//   - [Check] and [Guard] helpers for optimistic concurrency control
//     (lost-update prevention) on PUT, PATCH and DELETE, including optional
//     428 Precondition Required enforcement (RFC 6585).
package condreq
