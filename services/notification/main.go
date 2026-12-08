package main

import (
	"context"
	"time"

	"github.com/swathikrish753/ecommerce/pkg/config"
	"github.com/swathikrish753/ecommerce/pkg/httpserver"
	"github.com/swathikrish753/ecommerce/pkg/logger"
	"github.com/swathikrish753/ecommerce/pkg/rabbitmq"
	"github.com/swathikrish753/ecommerce/services/notification/internal/consumer"
	"github.com/swathikrish753/ecommerce/services/notification/internal/sender"
	"github.com/swathikrish753/ecommerce/services/notification/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := logger.New(cfg.ServiceName, cfg.LogLevel, cfg.IsProd())
	log.WithField("env", cfg.Env).Info("starting notification service")

	// HTTP only for /healthz and /readyz: this service has no public API.
	srv := httpserver.New(cfg.HTTPPort, log)

	conn, err := rabbitmq.Connect(cfg.AMQPURL)
	if err != nil {
		log.WithError(err).Fatal("could not connect to rabbitmq")
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		log.WithError(err).Fatal("could not open channel")
	}
	retryDelay := time.Duration(cfg.NotifyRetryDelayMS) * time.Millisecond
	if err := consumer.DeclareTopology(ch, retryDelay); err != nil {
		log.WithError(err).Fatal("could not declare topology")
	}

	// A separate channel for republishing retries: never publish and consume on
	// the same channel, a blocked publish would stall deliveries.
	retrier, err := rabbitmq.NewPublisher(conn, "")
	if err != nil {
		log.WithError(err).Fatal("could not create retry publisher")
	}
	log.Info("connected to rabbitmq")

	notifier := service.NewNotifier(sender.NewLogSender(log), service.NewMemoryDeduper(10_000))
	c := consumer.New(ch, retrier, notifier, consumer.Config{
		Prefetch:    cfg.NotifyPrefetch,
		MaxAttempts: cfg.NotifyMaxAttempts,
	}, log)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := c.Run(ctx); err != nil {
			// Lost the broker. Fail readiness and exit; the orchestrator restarts us
			// and the reconnect happens at startup. Simple and hard to get wrong.
			srv.SetReady(false)
			log.WithError(err).Fatal("consumer stopped")
		}
	}()

	// On SIGTERM: stop consuming, let the message in hand finish, then close.
	srv.OnShutdown(func(sctx context.Context) {
		cancel()
		select {
		case <-done:
		case <-sctx.Done():
		}
	})

	srv.SetReady(true)

	if err := srv.Run(); err != nil {
		log.WithError(err).Fatal("server exited with error")
	}
}
