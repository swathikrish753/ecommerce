package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	ServiceName   string // ECOM_SERVICE_NAME
	Env           string // ECOM_ENV
	HTTPPort      int    // ECOM_HTTP_PORT
	LogLevel      string // ECOM_LOG_LEVEL
	DBDSN         string // ECOM_DB_DSN
	JWTSecret     string // ECOM_JWT_SECRET
	JWTTTLMinutes int    // ECOM_JWT_TTL_MINUTES
	MongoURI      string // ECOM_MONGO_URI
	MongoDB       string // ECOM_MONGO_DB
	RedisAddr     string // ECOM_REDIS_ADDR
	RedisPassword string // ECOM_REDIS_PASSWORD
	RedisDB       int    // ECOM_REDIS_DB
	CartTTLHours  int    // ECOM_CART_TTL_HOURS

	// API Gateway (Day 6)
	AuthURL        string   // ECOM_AUTH_URL
	CatalogURL     string   // ECOM_CATALOG_URL
	CartURL        string   // ECOM_CART_URL
	RateLimitRPS   float64  // ECOM_RATE_LIMIT_RPS
	RateLimitBurst int      // ECOM_RATE_LIMIT_BURST
	CORSOrigins    []string // ECOM_CORS_ORIGINS (comma-separated)

	// gRPC (Day 7)
	GRPCPort         int    // ECOM_GRPC_PORT: where this service serves gRPC (catalog: 9081)
	CatalogGRPCAddr  string // ECOM_CATALOG_GRPC_ADDR: host:port the cart dials
	CatalogTimeoutMS int    // ECOM_CATALOG_TIMEOUT_MS: default per-call deadline to catalog

	// RabbitMQ (Day 8)
	AMQPURL            string // ECOM_AMQP_URL
	NotifyPrefetch     int    // ECOM_NOTIFY_PREFETCH: unacked messages the consumer may hold
	NotifyMaxAttempts  int    // ECOM_NOTIFY_MAX_ATTEMPTS: total tries before a message goes to the DLQ
	NotifyRetryDelayMS int    // ECOM_NOTIFY_RETRY_DELAY_MS: wait between tries (retry queue TTL)
}

func Load() (*Config, error) {
	v := viper.New()

	v.SetDefault("service_name", "service")
	v.SetDefault("env", "dev")
	v.SetDefault("http_port", 8080)
	v.SetDefault("log_level", "info")
	v.SetDefault("db_dsn", "postgres://ecom:ecom_pass@localhost:5432/ecom_auth?sslmode=disable")
	v.SetDefault("jwt_secret", "dev-secret-change-me")
	v.SetDefault("jwt_ttl_minutes", 60)
	v.SetDefault("mongo_uri", "mongodb://ecom:ecom_pass@localhost:27017")
	v.SetDefault("mongo_db", "ecom_catalog")
	v.SetDefault("redis_addr", "localhost:6379")
	v.SetDefault("redis_password", "")
	v.SetDefault("redis_db", 0)
	v.SetDefault("cart_ttl_hours", 168)
	v.SetDefault("auth_url", "http://localhost:8080")
	v.SetDefault("catalog_url", "http://localhost:8081")
	v.SetDefault("cart_url", "http://localhost:8082")
	v.SetDefault("rate_limit_rps", 10)
	v.SetDefault("rate_limit_burst", 20)
	v.SetDefault("cors_origins", "http://localhost:3000")
	v.SetDefault("grpc_port", 9090)
	v.SetDefault("catalog_grpc_addr", "localhost:9081")
	v.SetDefault("catalog_timeout_ms", 2000)
	v.SetDefault("amqp_url", "amqp://ecom:ecom_pass@localhost:5672/")
	v.SetDefault("notify_prefetch", 10)
	v.SetDefault("notify_max_attempts", 5)
	v.SetDefault("notify_retry_delay_ms", 5000)

	v.SetEnvPrefix("ECOM")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(".")
	v.AddConfigPath("./config")
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("read config file: %w", err)
		}
	}

	cfg := &Config{
		ServiceName:   v.GetString("service_name"),
		Env:           v.GetString("env"),
		HTTPPort:      v.GetInt("http_port"),
		LogLevel:      v.GetString("log_level"),
		DBDSN:         v.GetString("db_dsn"),
		JWTSecret:     v.GetString("jwt_secret"),
		JWTTTLMinutes: v.GetInt("jwt_ttl_minutes"),
		MongoURI:      v.GetString("mongo_uri"),
		MongoDB:       v.GetString("mongo_db"),
		RedisAddr:     v.GetString("redis_addr"),
		RedisPassword: v.GetString("redis_password"),
		RedisDB:       v.GetInt("redis_db"),
		CartTTLHours:  v.GetInt("cart_ttl_hours"),

		AuthURL:        v.GetString("auth_url"),
		CatalogURL:     v.GetString("catalog_url"),
		CartURL:        v.GetString("cart_url"),
		RateLimitRPS:   v.GetFloat64("rate_limit_rps"),
		RateLimitBurst: v.GetInt("rate_limit_burst"),
		CORSOrigins:    splitCSV(v.GetString("cors_origins")),

		GRPCPort:         v.GetInt("grpc_port"),
		CatalogGRPCAddr:  v.GetString("catalog_grpc_addr"),
		CatalogTimeoutMS: v.GetInt("catalog_timeout_ms"),

		AMQPURL:            v.GetString("amqp_url"),
		NotifyPrefetch:     v.GetInt("notify_prefetch"),
		NotifyMaxAttempts:  v.GetInt("notify_max_attempts"),
		NotifyRetryDelayMS: v.GetInt("notify_retry_delay_ms"),
	}
	return cfg, nil
}

// splitCSV turns "a, b,,c" into ["a" "b" "c"]. Env vars can't hold lists, so lists are comma-separated.
func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *Config) IsProd() bool {
	return c.Env == "prod"
}
