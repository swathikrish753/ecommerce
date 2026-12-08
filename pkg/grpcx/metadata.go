// Package grpcx holds the shared gRPC plumbing: a server with interceptors,
// health and reflection, and a client that propagates context across calls.
package grpcx

// gRPC metadata keys are lowercase (they travel as HTTP/2 headers).
const (
	MDRequestID = "x-request-id"
	MDUserID    = "x-user-id"
)
