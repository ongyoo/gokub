package httpserver

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	middleware "github.com/acme/demo/pkg/middleware/gin"
	"github.com/acme/demo/pkg/swagger"
)

// Server wraps a Gin engine and http.Server with graceful shutdown.
type Server struct {
	Router *gin.Engine
	server *http.Server
}

// NewServer creates a Gin server bound to the given port.
func NewServer(port string) *Server {
	router := gin.New()
	return &Server{Router: router, server: &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}}
}

// UseDefaults installs the standard middleware stack.
func (s *Server) UseDefaults() {
	s.Router.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
}

// RegisterHealth adds /health/live and /health/ready. When ready is non-nil it
// gates readiness (e.g. a database ping); pass nil for an always-ready service.
func (s *Server) RegisterHealth(ready func() error) {
	s.Router.GET("/health/live", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	s.Router.GET("/health/ready", func(c *gin.Context) {
		if ready != nil {
			if err := ready(); err != nil {
				logrus.Warnf("readiness check failed: %v", err)
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
}

// RegisterSwagger serves the OpenAPI document and Swagger UI under /swagger.
func (s *Server) RegisterSwagger() {
	s.Router.GET("/swagger", func(c *gin.Context) { c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swagger.Page)) })
	s.Router.GET("/swagger/doc.json", func(c *gin.Context) { c.Data(http.StatusOK, "application/json", swagger.Spec()) })
}

// API returns the /api route group that domains attach their routes to.
func (s *Server) API() *gin.RouterGroup { return s.Router.Group("/api") }

// Run starts the server and blocks until SIGINT or SIGTERM, then shuts down.
func (s *Server) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logrus.Infof("http server listening on %s", s.server.Addr)
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logrus.Errorf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	logrus.Info("shutting down http server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.server.Shutdown(shutdownCtx)
}
