package grpcx

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/swathikrish753/ecommerce/pkg/reqctx"
)

// Dial creates a client connection to target ("host:port").
//
// grpc.NewClient is lazy: it does not connect until the first RPC, and it
// reconnects on its own. One *grpc.ClientConn is meant to be shared by the whole
// process (it multiplexes every call over one HTTP/2 connection), so build it in
// main and close it on shutdown.
//
// defaultTimeout is applied only when the caller's context has no deadline, so a
// forgotten timeout can never hang a request forever. Plaintext for now; mTLS
// arrives on Day 19.
func Dial(target string, defaultTimeout time.Duration, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	base := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(
			timeoutUnary(defaultTimeout),
			propagateUnary(),
		),
	}
	conn, err := grpc.NewClient(target, append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("grpc client %s: %w", target, err)
	}
	return conn, nil
}

// timeoutUnary adds a deadline when the caller did not set one. If the caller did
// (for example an HTTP request with its own budget), that deadline is kept, and gRPC
// sends it to the server in the grpc-timeout header automatically.
func timeoutUnary(d time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if _, ok := ctx.Deadline(); !ok && d > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// propagateUnary copies request id and user id from the context into outgoing metadata.
// Context values never cross the network by themselves; this is the bridge.
func propagateUnary() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if id := reqctx.RequestID(ctx); id != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, MDRequestID, id)
		}
		if id := reqctx.UserID(ctx); id != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, MDUserID, id)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}
