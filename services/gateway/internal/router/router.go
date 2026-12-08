package router

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"

	"github.com/swathikrish753/ecommerce/services/gateway/internal/auth"
	"github.com/swathikrish753/ecommerce/services/gateway/internal/proxy"
)

// UserHeader is what downstream services trust as the caller's identity.
const UserHeader = "X-User-ID"

type Config struct {
	AuthURL        string
	CatalogURL     string
	CartURL        string
	JWTSecret      string
	RateLimitRPS   float64
	RateLimitBurst int
	CORSOrigins    []string
}

// Register wires CORS, rate limiting, JWT checks and the upstream routes onto e.
func Register(e *echo.Echo, cfg Config, log *logrus.Entry) error {
	authProxy, err := proxy.New(cfg.AuthURL, "/auth", log)
	if err != nil {
		return err
	}
	catalogProxy, err := proxy.New(cfg.CatalogURL, "", log)
	if err != nil {
		return err
	}
	cartProxy, err := proxy.New(cfg.CartURL, "", log)
	if err != nil {
		return err
	}

	// The gateway is the edge, so the client IP is the TCP peer. Trusting X-Forwarded-For here
	// would let anyone dodge the rate limit by sending a fake header. (Behind an Ingress on
	// Day 16 this becomes ExtractIPFromXFFHeader with the Ingress as a trusted proxy.)
	e.IPExtractor = echo.ExtractIPDirect()

	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: cfg.CORSOrigins,
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{echo.HeaderAuthorization, echo.HeaderContentType, echo.HeaderXRequestID},
		MaxAge:       600,
	}))

	// Token bucket per client IP: RPS refill rate, Burst bucket size.
	e.Use(middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Skipper: func(c echo.Context) bool {
			p := c.Path()
			return p == "/healthz" || p == "/readyz"
		},
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:  rate.Limit(cfg.RateLimitRPS),
			Burst: cfg.RateLimitBurst,
		}),
		IdentifierExtractor: func(c echo.Context) (string, error) { return c.RealIP(), nil },
		DenyHandler: func(c echo.Context, _ string, _ error) error {
			return echo.NewHTTPError(http.StatusTooManyRequests, "rate limit exceeded")
		},
	}))

	// Never trust an identity header from the outside world. Strip it on every request,
	// and forward the request id so logs can be joined across services.
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Request().Header.Del(UserHeader)
			if id := c.Response().Header().Get(echo.HeaderXRequestID); id != "" {
				c.Request().Header.Set(echo.HeaderXRequestID, id)
			}
			return next(c)
		}
	})

	requireAuth := RequireJWT(auth.NewVerifier(cfg.JWTSecret))

	// Public: register/login.
	e.Any("/auth/*", echo.WrapHandler(authProxy))

	// Catalog: browsing is public, writes need a token.
	catalog := echo.WrapHandler(catalogProxy)
	e.GET("/products", catalog)
	e.GET("/products/:id", catalog)
	e.POST("/products", catalog, requireAuth)

	// Cart: always per user, always authenticated.
	cart := echo.WrapHandler(cartProxy)
	e.Any("/cart", cart, requireAuth)
	e.Any("/cart/*", cart, requireAuth)

	return nil
}

// RequireJWT verifies the Bearer token and injects the user id for downstream services.
func RequireJWT(v *auth.Verifier) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Request().Header.Get(echo.HeaderAuthorization)
			token, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || token == "" {
				return echo.NewHTTPError(http.StatusUnauthorized, "missing bearer token")
			}
			userID, err := v.Verify(token)
			if err != nil {
				return echo.NewHTTPError(http.StatusUnauthorized, "invalid or expired token")
			}
			c.Request().Header.Set(UserHeader, userID)
			return next(c)
		}
	}
}
