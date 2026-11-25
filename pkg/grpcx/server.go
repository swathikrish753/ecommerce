package grpcx

import (
	"context"
	"fmt"
	"net"
	"runtime/debug"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"github.com/swathikrish753/ecommerce/pkg/reqctx"
)

// Server wraps a grpc.Server with the standard health service.
type Server struct {
	GRPC   *grpc.Server
	health *health.Server
	log    *logrus.Entry
	port   int
}

// NewServer builds a gRPC server with recovery, context and logging interceptors,
// the standard health service (grpc.health.v1) and reflection (for grpcurl).
func NewServer(port int, log *logrus.Entry) *Server {
	g := grpc.NewServer(
		// Order matters: recovery is outermost so it also catches panics in the others.
		grpc.ChainUnaryInterceptor(
			recoveryUnary(log),
			contextUnary(),
			loggingUnary(log),
		),
	)

	h := health.NewServer()
	// Start NOT_SERVING; flip with SetServing once dependencies are connected,
	// exactly like /readyz on the HTTP side.
	h.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	healthpb.RegisterHealthServer(g, h)
	reflection.Register(g)

	return &Server{GRPC: g, health: h, log: log, port: port}
}

// SetServing flips the overall health status reported to clients and probes.
func (s *Server) SetServing(ok bool) {
	st := healthpb.HealthCheckResponse_NOT_SERVING
	if ok {
		st = healthpb.HealthCheckResponse_SERVING
	}
	s.health.SetServingStatus("", st)
}

// Start listens and serves in a goroutine. It returns once the port is bound,
// so a bind error (port in use) is reported to the caller instead of being lost.
func (s *Server) Start() error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", s.port))
	if err != nil {
		return fmt.Errorf("grpc listen: %w", err)
	}
	s.log.WithField("addr", lis.Addr().String()).Info("grpc server starting")
	go s.Serve(lis)
	return nil
}

// Serve blocks serving on lis. Tests pass an in-memory bufconn listener here.
func (s *Server) Serve(lis net.Listener) {
	if err := s.GRPC.Serve(lis); err != nil {
		s.log.WithError(err).Error("grpc server stopped")
	}
}

// Stop drains in-flight RPCs, but never waits longer than ctx allows.
func (s *Server) Stop(ctx context.Context) {
	s.health.Shutdown() // report NOT_SERVING so clients stop sending new calls
	done := make(chan struct{})
	go func() {
		s.GRPC.GracefulStop()
		close(done)
	}()
	select {
	case <-done:
		s.log.Info("grpc server stopped cleanly")
	case <-ctx.Done():
		s.GRPC.Stop() // hard stop: cancel whatever is still running
		s.log.Warn("grpc server force-stopped")
	}
}

// recoveryUnary turns a panic in a handler into codes.Internal instead of killing the process.
func recoveryUnary(log *logrus.Entry) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.WithFields(logrus.Fields{"method": info.FullMethod, "panic": r}).
					Error("grpc handler panic\n" + string(debug.Stack()))
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, req)
	}
}

// contextUnary copies request id and user id from incoming metadata into the context,
// so handlers (and any further outgoing calls) see them through pkg/reqctx.
func contextUnary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			if v := md.Get(MDRequestID); len(v) > 0 {
				ctx = reqctx.WithRequestID(ctx, v[0])
			}
			if v := md.Get(MDUserID); len(v) > 0 {
				ctx = reqctx.WithUserID(ctx, v[0])
			}
		}
		return handler(ctx, req)
	}
}

// loggingUnary logs one line per RPC with method, status code, duration and request id.
func loggingUnary(log *logrus.Entry) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		entry := log.WithFields(logrus.Fields{
			"method":     info.FullMethod,
			"code":       status.Code(err).String(),
			"duration":   time.Since(start).String(),
			"request_id": reqctx.RequestID(ctx),
		})
		if err != nil && status.Code(err) == codes.Internal {
			entry.WithError(err).Error("grpc call")
		} else {
			entry.Info("grpc call")
		}
		return resp, err
	}
}
