package grpcx_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"

	"github.com/swathikrish753/ecommerce/pkg/grpcx"
)

// startBufconn runs a grpcx.Server on an in-memory listener: real gRPC, real
// HTTP/2 framing, real interceptors, but no TCP port and no flakiness.
func startBufconn(t *testing.T) (*grpcx.Server, *grpc.ClientConn) {
	t.Helper()
	log := logrus.New()
	log.SetOutput(io.Discard)

	srv := grpcx.NewServer(0, log.WithField("service", "test"))
	lis := bufconn.Listen(1 << 20)
	go srv.Serve(lis)
	t.Cleanup(func() { srv.GRPC.Stop() })

	conn, err := grpcx.Dial("passthrough:///bufnet", time.Second,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return srv, conn
}

func TestHealth_FlipsWithSetServing(t *testing.T) {
	srv, conn := startBufconn(t)
	hc := healthpb.NewHealthClient(conn)
	ctx := context.Background()

	resp, err := hc.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_NOT_SERVING {
		t.Fatalf("want NOT_SERVING before deps are up, got %v", resp.GetStatus())
	}

	srv.SetServing(true)
	resp, err = hc.Check(ctx, &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("want SERVING, got %v", resp.GetStatus())
	}
}
