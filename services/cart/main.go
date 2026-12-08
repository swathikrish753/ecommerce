package main

import (
	"context"
	"time"

	"github.com/swathikrish753/ecommerce/pkg/config"
	"github.com/swathikrish753/ecommerce/pkg/grpcx"
	"github.com/swathikrish753/ecommerce/pkg/httpserver"
	"github.com/swathikrish753/ecommerce/pkg/logger"
	pkgredis "github.com/swathikrish753/ecommerce/pkg/redis"
	"github.com/swathikrish753/ecommerce/services/cart/internal/catalogclient"
	"github.com/swathikrish753/ecommerce/services/cart/internal/handler"
	"github.com/swathikrish753/ecommerce/services/cart/internal/repository"
	"github.com/swathikrish753/ecommerce/services/cart/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := logger.New(cfg.ServiceName, cfg.LogLevel, cfg.IsProd())
	log.WithField("env", cfg.Env).Info("starting cart service")

	srv := httpserver.New(cfg.HTTPPort, log)

	ctx := context.Background()
	rdb, err := pkgredis.New(ctx, pkgredis.Config{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	if err != nil {
		log.WithError(err).Fatal("could not connect to redis")
	}
	defer rdb.Close()
	log.Info("connected to redis")

	ttl := time.Duration(cfg.CartTTLHours) * time.Hour
	cartRepo := repository.NewCartRedis(rdb, ttl)

	// Day 7: one shared gRPC connection to the catalog for the whole process.
	// NewClient is lazy, so a catalog that is still starting does not block the cart:
	// the cart stays ready, and catalog calls fail fast until it is back.
	catalogConn, err := grpcx.Dial(cfg.CatalogGRPCAddr, time.Duration(cfg.CatalogTimeoutMS)*time.Millisecond)
	if err != nil {
		log.WithError(err).Fatal("could not create catalog client")
	}
	defer catalogConn.Close()
	log.WithField("catalog", cfg.CatalogGRPCAddr).Info("catalog grpc client ready")

	cartSvc := service.NewCart(cartRepo, catalogclient.New(catalogConn))
	handler.NewCartHandler(cartSvc).Register(srv.Echo)

	srv.SetReady(true)

	if err := srv.Run(); err != nil {
		log.WithError(err).Fatal("server exited with error")
	}
}
