// Package reqctx carries request-scoped values (request id, user id) in a
// context.Context so they can cross process boundaries: HTTP headers in,
// context in the middle, gRPC metadata out, and back again on the other side.
package reqctx

import "context"

// Unexported key type: no other package can collide with (or forge) these keys.
type ctxKey int

const (
	requestIDKey ctxKey = iota
	userIDKey
)

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

func WithUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, userIDKey, id)
}

func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey).(string)
	return id
}
