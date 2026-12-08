package main

import (
	"github.com/swathikrish753/ecommerce/pkg/config"
	"github.com/swathikrish753/ecommerce/pkg/httpserver"
	"github.com/swathikrish753/ecommerce/pkg/logger"
	"github.com/swathikrish753/ecommerce/services/gateway/internal/router"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := logger.New(cfg.ServiceName, cfg.LogLevel, cfg.IsProd())
	log.WithField("env", cfg.Env).Info("starting api gateway")

	srv := httpserver.New(cfg.HTTPPort, log)

	err = router.Register(srv.Echo, router.Config{
		AuthURL:        cfg.AuthURL,
		CatalogURL:     cfg.CatalogURL,
		CartURL:        cfg.CartURL,
		JWTSecret:      cfg.JWTSecret,
		RateLimitRPS:   cfg.RateLimitRPS,
		RateLimitBurst: cfg.RateLimitBurst,
		CORSOrigins:    cfg.CORSOrigins,
	}, log)
	if err != nil {
		log.WithError(err).Fatal("could not build routes")
	}

	// The gateway owns no datastore, so it is ready once routes are built.
	// If an upstream is down, that route returns 502 instead of failing the whole gateway.
	srv.SetReady(true)

	if err := srv.Run(); err != nil {
		log.WithError(err).Fatal("server exited with error")
	}
}
