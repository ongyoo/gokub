package generator

import "fmt"

// kitMainFile returns the cmd/<service>/main.go entrypoint. It is framework
// agnostic: the httpserver package (selected by import path) exposes the same
// UseDefaults/RegisterHealth/RegisterSwagger/API surface for every framework.
// A database=none project drops the db.Open block and passes a nil readiness
// probe with an argument-less in-memory repository.
func kitMainFile(module, framework, domain, database string) string {
	dbImport, openBlock, readyArg := "", "", "nil"
	depsCtor := "app.NewDeps()"
	if database != "none" {
		dbImport = fmt.Sprintf("\tdb \"%s/pkg/database/%s\"\n", module, databaseDir(database))
		openBlock = fmt.Sprintf("\tdatabase, err := db.Open(%s)\n"+
			"\tif err != nil {\n\t\tlogrus.Fatalf(\"connect database: %%v\", err)\n\t}\n\n", dbOpenArgs(database))
		readyArg = "func() error { return db.Ping(database) }"
		depsCtor = "app.NewDeps(database)"
	}
	return fmt.Sprintf(`package main

import (
	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/app"
	"%[1]s/internal/%[2]s"
%[4]s	httpserver "%[1]s/pkg/httpserver/%[3]s"
)

// @BasePath /api
//
// The base path matches server.API(), so the OpenAPI paths that make docs
// writes are the real routes (gokub doctor compares the two).
func main() {
	cfg := config.Load()

%[5]s	server := httpserver.NewServer(cfg.Port)
	server.UseDefaults()
	server.RegisterHealth(%[6]s)
	server.RegisterSwagger()

	// api is the shared route group every domain mounts under. Attach
	// group-wide middleware (e.g. auth) here and all domains inherit it.
	api := server.API()
	deps := %[7]s
	if err := %[2]s.Register(api, deps); err != nil {
		logrus.Fatalf("register %[2]s: %%v", err)
	}
	// gokub:register

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %%v", err)
	}
}
`, module, domain, framework, dbImport, openBlock, readyArg, depsCtor)
}

func kitHTTPServerFile(module, framework string) string {
	switch framework {
	case "fiber":
		return kitFiberServer(module)
	case "fiber-v2":
		return kitFiberV2Server(module)
	case "echo":
		return kitEchoServer(module)
	default:
		return kitGinServer(module)
	}
}

func kitMiddlewareFile(framework string) string {
	switch framework {
	case "fiber":
		return kitFiberMiddleware()
	case "fiber-v2":
		return kitFiberV2Middleware()
	case "echo":
		return kitEchoMiddleware()
	default:
		return kitGinMiddleware()
	}
}

func kitHandlerFile(module, framework, domain, typeName, style string, fields []Field) string {
	assign := fieldAssignments(fields)
	if style == "result" {
		return kitResultHandler(module, framework, domain, typeName, assign)
	}
	switch framework {
	case "fiber":
		return kitFiberHandler(module, domain, typeName, assign)
	case "fiber-v2":
		return kitFiberV2Handler(module, domain, typeName, assign)
	case "echo":
		return kitEchoHandler(module, domain, typeName, assign)
	default:
		return kitGinHandler(module, domain, typeName, assign)
	}
}

func kitRouterFile(framework, domain string) string {
	switch framework {
	case "fiber":
		return kitFiberRouter(domain)
	case "fiber-v2":
		return kitFiberV2Router(domain)
	case "echo":
		return kitEchoRouter(domain)
	default:
		return kitGinRouter(domain)
	}
}

// ---------------------------------------------------------------------------
// pkg/httpserver
// ---------------------------------------------------------------------------

func kitFiberServer(module string) string {
	return fmt.Sprintf(`package httpserver

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/sirupsen/logrus"

	middleware "%[1]s/pkg/middleware/fiber"
	"%[1]s/pkg/swagger"
)

// Server wraps a Fiber application with graceful shutdown.
type Server struct {
	App  *fiber.App
	Addr string
}

// NewServer creates a Fiber server bound to the given port.
func NewServer(port string) *Server {
	app := fiber.New(fiber.Config{
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	})
	return &Server{App: app, Addr: ":" + port}
}

// UseDefaults installs the standard middleware stack.
func (s *Server) UseDefaults() {
	s.App.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
}

// RegisterHealth adds /health/live and /health/ready. When ready is non-nil it
// gates readiness (e.g. a database ping); pass nil for an always-ready service.
func (s *Server) RegisterHealth(ready func() error) {
	s.App.Get("/health/live", func(c fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	s.App.Get("/health/ready", func(c fiber.Ctx) error {
		if ready != nil {
			if err := ready(); err != nil {
				logrus.Warnf("readiness check failed: %%v", err)
				return c.Status(http.StatusServiceUnavailable).JSON(fiber.Map{"status": "unavailable"})
			}
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})
}

// RegisterSwagger serves the OpenAPI document and Swagger UI under /swagger.
func (s *Server) RegisterSwagger() {
	s.App.Get("/swagger", func(c fiber.Ctx) error { return c.Type("html").Send([]byte(swagger.Page)) })
	s.App.Get("/swagger/doc.json", func(c fiber.Ctx) error { return c.Type("json").Send(swagger.Spec()) })
}

// API returns the /api route group that domains attach their routes to.
func (s *Server) API() fiber.Router { return s.App.Group("/api") }

// Run starts the server and blocks until SIGINT or SIGTERM, then shuts down.
func (s *Server) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logrus.Infof("http server listening on %%s", s.Addr)
		if err := s.App.Listen(s.Addr); err != nil {
			logrus.Errorf("listen: %%v", err)
		}
	}()

	<-ctx.Done()
	logrus.Info("shutting down http server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.App.ShutdownWithContext(shutdownCtx)
}
`, module)
}

func kitGinServer(module string) string {
	return fmt.Sprintf(`package httpserver

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	middleware "%[1]s/pkg/middleware/gin"
	"%[1]s/pkg/swagger"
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
				logrus.Warnf("readiness check failed: %%v", err)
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
		logrus.Infof("http server listening on %%s", s.server.Addr)
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logrus.Errorf("listen: %%v", err)
		}
	}()

	<-ctx.Done()
	logrus.Info("shutting down http server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.server.Shutdown(shutdownCtx)
}
`, module)
}

func kitEchoServer(module string) string {
	return fmt.Sprintf(`package httpserver

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"

	middleware "%[1]s/pkg/middleware/echo"
	"%[1]s/pkg/swagger"
)

// Server wraps an Echo instance with graceful shutdown.
type Server struct {
	Echo *echo.Echo
	Addr string
}

// NewServer creates an Echo server bound to the given port.
func NewServer(port string) *Server {
	e := echo.New()
	e.HideBanner = true
	e.Server.ReadHeaderTimeout = 5 * time.Second
	e.Server.ReadTimeout = 15 * time.Second
	e.Server.WriteTimeout = 30 * time.Second
	e.Server.IdleTimeout = 60 * time.Second
	return &Server{Echo: e, Addr: ":" + port}
}

// UseDefaults installs the standard middleware stack.
func (s *Server) UseDefaults() {
	s.Echo.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
}

// RegisterHealth adds /health/live and /health/ready. When ready is non-nil it
// gates readiness (e.g. a database ping); pass nil for an always-ready service.
func (s *Server) RegisterHealth(ready func() error) {
	s.Echo.GET("/health/live", func(c echo.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) })
	s.Echo.GET("/health/ready", func(c echo.Context) error {
		if ready != nil {
			if err := ready(); err != nil {
				logrus.Warnf("readiness check failed: %%v", err)
				return c.JSON(http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			}
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
}

// RegisterSwagger serves the OpenAPI document and Swagger UI under /swagger.
func (s *Server) RegisterSwagger() {
	s.Echo.GET("/swagger", func(c echo.Context) error { return c.HTML(http.StatusOK, swagger.Page) })
	s.Echo.GET("/swagger/doc.json", func(c echo.Context) error { return c.JSONBlob(http.StatusOK, swagger.Spec()) })
}

// API returns the /api route group that domains attach their routes to.
func (s *Server) API() *echo.Group { return s.Echo.Group("/api") }

// Run starts the server and blocks until SIGINT or SIGTERM, then shuts down.
func (s *Server) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logrus.Infof("http server listening on %%s", s.Addr)
		if err := s.Echo.Start(s.Addr); err != nil && err != http.ErrServerClosed {
			logrus.Errorf("listen: %%v", err)
		}
	}()

	<-ctx.Done()
	logrus.Info("shutting down http server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.Echo.Shutdown(shutdownCtx)
}
`, module)
}

// ---------------------------------------------------------------------------
// pkg/middleware
// ---------------------------------------------------------------------------

func kitFiberMiddleware() string {
	return `package middleware

import (
	"os"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// RequestLogger logs one structured line per request.
func RequestLogger() fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		logrus.WithFields(logrus.Fields{
			"method":      c.Method(),
			"path":        c.Path(),
			"status":      c.Response().StatusCode(),
			"duration_ms": time.Since(start).Milliseconds(),
		}).Info("http request")
		return err
	}
}

// Recover converts panics into 500 responses.
func Recover() fiber.Handler {
	return func(c fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				logrus.Errorf("panic recovered: %v", r)
				err = c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "internal server error"})
			}
		}()
		return c.Next()
	}
}

// SecureHeaders sets conservative security response headers.
func SecureHeaders() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Referrer-Policy", "no-referrer")
		return c.Next()
	}
}

// RequestID ensures every request carries an X-Request-ID for tracing.
func RequestID() fiber.Handler {
	return func(c fiber.Ctx) error {
		id := c.Get("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
		}
		c.Set("X-Request-ID", id)
		c.Locals("request_id", id)
		return c.Next()
	}
}

// CORS applies cross-origin headers and answers preflight requests. Set
// CORS_ALLOW_ORIGIN to restrict the allowed origin (defaults to *).
func CORS() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set("Access-Control-Allow-Origin", corsOrigin())
		c.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-Request-ID")
		if c.Method() == fiber.MethodOptions {
			return c.SendStatus(fiber.StatusNoContent)
		}
		return c.Next()
	}
}

func corsOrigin() string {
	if origin := os.Getenv("CORS_ALLOW_ORIGIN"); origin != "" {
		return origin
	}
	return "*"
}
`
}

func kitGinMiddleware() string {
	return `package middleware

import (
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// RequestLogger logs one structured line per request.
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		logrus.WithFields(logrus.Fields{
			"method":      c.Request.Method,
			"path":        c.Request.URL.Path,
			"status":      c.Writer.Status(),
			"duration_ms": time.Since(start).Milliseconds(),
		}).Info("http request")
	}
}

// Recover converts panics into 500 responses.
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				logrus.Errorf("panic recovered: %v", r)
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"success": false, "message": "internal server error"})
			}
		}()
		c.Next()
	}
}

// SecureHeaders sets conservative security response headers.
func SecureHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Next()
	}
}

// RequestID ensures every request carries an X-Request-ID for tracing.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
		}
		c.Writer.Header().Set("X-Request-ID", id)
		c.Set("request_id", id)
		c.Next()
	}
}

// CORS applies cross-origin headers and answers preflight requests. Set
// CORS_ALLOW_ORIGIN to restrict the allowed origin (defaults to *).
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", corsOrigin())
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-Request-ID")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func corsOrigin() string {
	if origin := os.Getenv("CORS_ALLOW_ORIGIN"); origin != "" {
		return origin
	}
	return "*"
}
`
}

func kitEchoMiddleware() string {
	return `package middleware

import (
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"
)

// RequestLogger logs one structured line per request.
func RequestLogger() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			logrus.WithFields(logrus.Fields{
				"method":      c.Request().Method,
				"path":        c.Request().URL.Path,
				"status":      c.Response().Status,
				"duration_ms": time.Since(start).Milliseconds(),
			}).Info("http request")
			return err
		}
	}
}

// Recover converts panics into 500 responses.
func Recover() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) (err error) {
			defer func() {
				if r := recover(); r != nil {
					logrus.Errorf("panic recovered: %v", r)
					err = c.JSON(http.StatusInternalServerError, map[string]any{"success": false, "message": "internal server error"})
				}
			}()
			return next(c)
		}
	}
}

// SecureHeaders sets conservative security response headers.
func SecureHeaders() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Response().Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			return next(c)
		}
	}
}

// RequestID ensures every request carries an X-Request-ID for tracing.
func RequestID() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id := c.Request().Header.Get("X-Request-ID")
			if id == "" {
				id = uuid.NewString()
			}
			c.Response().Header().Set("X-Request-ID", id)
			c.Set("request_id", id)
			return next(c)
		}
	}
}

// CORS applies cross-origin headers and answers preflight requests. Set
// CORS_ALLOW_ORIGIN to restrict the allowed origin (defaults to *).
func CORS() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Response().Header()
			h.Set("Access-Control-Allow-Origin", corsOrigin())
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-Request-ID")
			if c.Request().Method == http.MethodOptions {
				return c.NoContent(http.StatusNoContent)
			}
			return next(c)
		}
	}
}

func corsOrigin() string {
	if origin := os.Getenv("CORS_ALLOW_ORIGIN"); origin != "" {
		return origin
	}
	return "*"
}
`
}

// ---------------------------------------------------------------------------
// internal/<domain>/handler.go and router.go
// ---------------------------------------------------------------------------

func kitFiberHandler(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler {
	return Handler{service: service}
}

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Param    page      query  int     false  "page number"
// @Param    pageSize  query  int     false  "page size"
// @Param    search    query  string  false  "search term"
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c fiber.Ctx) error {
	page := utils.Atoi(c.Query("page"), 1)
	pageSize := utils.Atoi(c.Query("pageSize"), 20)
	items, total, err := h.service.List(c.Context(), Query{Page: page, PageSize: pageSize, Search: c.Query("search")})
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(page),
		PerPage:     int64(pageSize),
		TotalPage:   totalPages(total, pageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c fiber.Ctx) error {
	var req %[4]s
	if err := c.Bind().Body(&req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := validator.Struct(req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	item := %[3]s{%[5]s}
	if err := h.service.Create(c.Context(), &item); err != nil {
		return respondError(c, err)
	}
	return c.Status(http.StatusCreated).JSON(api.APIResponse[%[3]s]{Success: true, Result: item})
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c fiber.Ctx) error {
	id := c.Params("id")
	item, err := h.service.Get(c.Context(), id)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c fiber.Ctx) error {
	id := c.Params("id")
	var updates map[string]any
	if err := c.Bind().Body(&updates); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if len(updates) == 0 {
		return fail(c, http.StatusBadRequest, "no fields to update")
	}
	item, err := h.service.Update(c.Context(), id, updates)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c fiber.Ctx) error {
	id := c.Params("id")
	if err := h.service.Delete(c.Context(), id); err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIMessage{Success: true, Message: "deleted"})
}

// respondError maps a service error to an HTTP response, translating a
// not-found sentinel to 404 and hiding any other internal error behind a
// generic 500 (the real error is logged, never returned to the client).
func respondError(c fiber.Ctx, err error) error {
	if errors.Is(err, ErrNotFound) {
		return fail(c, http.StatusNotFound, "not found")
	}
	logrus.WithError(err).Error("%[2]s request failed")
	return fail(c, http.StatusInternalServerError, "internal server error")
}

func fail(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitFiberRouter(domain string) string {
	return fmt.Sprintf(`package %s

import "github.com/gofiber/fiber/v3"

// SetRoutes attaches the resource endpoints to the router group, applying any
// group-scoped middleware passed by the caller.
func SetRoutes(router fiber.Router, h Handler, middlewares ...fiber.Handler) {
	for _, m := range middlewares {
		router.Use(m)
	}
	router.Get("/", h.List)
	router.Post("/", h.Create)
	router.Get("/:id", h.Get)
	router.Patch("/:id", h.Update)
	router.Delete("/:id", h.Delete)
}
`, domain)
}

func kitGinHandler(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler {
	return Handler{service: service}
}

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Param    page      query  int     false  "page number"
// @Param    pageSize  query  int     false  "page size"
// @Param    search    query  string  false  "search term"
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c *gin.Context) {
	page := utils.Atoi(c.Query("page"), 1)
	pageSize := utils.Atoi(c.Query("pageSize"), 20)
	items, total, err := h.service.List(c.Request.Context(), Query{Page: page, PageSize: pageSize, Search: c.Query("search")})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(page),
		PerPage:     int64(pageSize),
		TotalPage:   totalPages(total, pageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c *gin.Context) {
	var req %[4]s
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validator.Struct(req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	item := %[3]s{%[5]s}
	if err := h.service.Create(c.Request.Context(), &item); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, api.APIResponse[%[3]s]{Success: true, Result: item})
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c *gin.Context) {
	id := c.Param("id")
	item, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c *gin.Context) {
	id := c.Param("id")
	var updates map[string]any
	if err := c.ShouldBindJSON(&updates); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if len(updates) == 0 {
		fail(c, http.StatusBadRequest, "no fields to update")
		return
	}
	item, err := h.service.Update(c.Request.Context(), id, updates)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIMessage{Success: true, Message: "deleted"})
}

// respondError maps a service error to an HTTP response, translating a
// not-found sentinel to 404 and hiding any other internal error behind a
// generic 500 (the real error is logged, never returned to the client).
func respondError(c *gin.Context, err error) {
	if errors.Is(err, ErrNotFound) {
		fail(c, http.StatusNotFound, "not found")
		return
	}
	logrus.WithError(err).Error("%[2]s request failed")
	fail(c, http.StatusInternalServerError, "internal server error")
}

func fail(c *gin.Context, status int, message string) {
	c.JSON(status, api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitGinRouter(domain string) string {
	return fmt.Sprintf(`package %s

import "github.com/gin-gonic/gin"

// SetRoutes attaches the resource endpoints to the router group, applying any
// group-scoped middleware passed by the caller.
func SetRoutes(group *gin.RouterGroup, h Handler, middlewares ...gin.HandlerFunc) {
	group.Use(middlewares...)
	group.GET("", h.List)
	group.POST("", h.Create)
	group.GET("/:id", h.Get)
	group.PATCH("/:id", h.Update)
	group.DELETE("/:id", h.Delete)
}
`, domain)
}

func kitEchoHandler(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler {
	return Handler{service: service}
}

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Param    page      query  int     false  "page number"
// @Param    pageSize  query  int     false  "page size"
// @Param    search    query  string  false  "search term"
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c echo.Context) error {
	page := utils.Atoi(c.QueryParam("page"), 1)
	pageSize := utils.Atoi(c.QueryParam("pageSize"), 20)
	items, total, err := h.service.List(c.Request().Context(), Query{Page: page, PageSize: pageSize, Search: c.QueryParam("search")})
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(page),
		PerPage:     int64(pageSize),
		TotalPage:   totalPages(total, pageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c echo.Context) error {
	var req %[4]s
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := validator.Struct(req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	item := %[3]s{%[5]s}
	if err := h.service.Create(c.Request().Context(), &item); err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusCreated, api.APIResponse[%[3]s]{Success: true, Result: item})
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c echo.Context) error {
	id := c.Param("id")
	item, err := h.service.Get(c.Request().Context(), id)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c echo.Context) error {
	id := c.Param("id")
	var updates map[string]any
	if err := c.Bind(&updates); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if len(updates) == 0 {
		return fail(c, http.StatusBadRequest, "no fields to update")
	}
	item, err := h.service.Update(c.Request().Context(), id, updates)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c echo.Context) error {
	id := c.Param("id")
	if err := h.service.Delete(c.Request().Context(), id); err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.APIMessage{Success: true, Message: "deleted"})
}

// respondError maps a service error to an HTTP response, translating a
// not-found sentinel to 404 and hiding any other internal error behind a
// generic 500 (the real error is logged, never returned to the client).
func respondError(c echo.Context, err error) error {
	if errors.Is(err, ErrNotFound) {
		return fail(c, http.StatusNotFound, "not found")
	}
	logrus.WithError(err).Error("%[2]s request failed")
	return fail(c, http.StatusInternalServerError, "internal server error")
}

func fail(c echo.Context, status int, message string) error {
	return c.JSON(status, api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitEchoRouter(domain string) string {
	return fmt.Sprintf(`package %s

import "github.com/labstack/echo/v4"

// SetRoutes attaches the resource endpoints to the router group, applying any
// group-scoped middleware passed by the caller.
func SetRoutes(group *echo.Group, h Handler, middlewares ...echo.MiddlewareFunc) {
	group.Use(middlewares...)
	group.GET("", h.List)
	group.POST("", h.Create)
	group.GET("/:id", h.Get)
	group.PATCH("/:id", h.Update)
	group.DELETE("/:id", h.Delete)
}
`, domain)
}

// ---------------------------------------------------------------------------
// Fiber v2 variants
// ---------------------------------------------------------------------------

func kitFiberV2Server(module string) string {
	return fmt.Sprintf(`package httpserver

import (
	"context"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"

	middleware "%[1]s/pkg/middleware/fiber-v2"
	"%[1]s/pkg/swagger"
)

// Server wraps a Fiber v2 application with graceful shutdown.
type Server struct {
	App  *fiber.App
	Addr string
}

// NewServer creates a Fiber server bound to the given port.
func NewServer(port string) *Server {
	app := fiber.New(fiber.Config{
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	})
	return &Server{App: app, Addr: ":" + port}
}

// UseDefaults installs the standard middleware stack.
func (s *Server) UseDefaults() {
	s.App.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
}

// RegisterHealth adds /health/live and /health/ready. When ready is non-nil it
// gates readiness (e.g. a database ping); pass nil for an always-ready service.
func (s *Server) RegisterHealth(ready func() error) {
	s.App.Get("/health/live", func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	s.App.Get("/health/ready", func(c *fiber.Ctx) error {
		if ready != nil {
			if err := ready(); err != nil {
				logrus.Warnf("readiness check failed: %%v", err)
				return c.Status(http.StatusServiceUnavailable).JSON(fiber.Map{"status": "unavailable"})
			}
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})
}

// RegisterSwagger serves the OpenAPI document and Swagger UI under /swagger.
func (s *Server) RegisterSwagger() {
	s.App.Get("/swagger", func(c *fiber.Ctx) error { return c.Type("html").Send([]byte(swagger.Page)) })
	s.App.Get("/swagger/doc.json", func(c *fiber.Ctx) error { return c.Type("json").Send(swagger.Spec()) })
}

// API returns the /api route group that domains attach their routes to.
func (s *Server) API() fiber.Router { return s.App.Group("/api") }

// Run starts the server and blocks until SIGINT or SIGTERM, then shuts down.
func (s *Server) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logrus.Infof("http server listening on %%s", s.Addr)
		if err := s.App.Listen(s.Addr); err != nil {
			logrus.Errorf("listen: %%v", err)
		}
	}()

	<-ctx.Done()
	logrus.Info("shutting down http server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.App.ShutdownWithContext(shutdownCtx)
}
`, module)
}

func kitFiberV2Middleware() string {
	return `package middleware

import (
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// RequestLogger logs one structured line per request.
func RequestLogger() fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		logrus.WithFields(logrus.Fields{
			"method":      c.Method(),
			"path":        c.Path(),
			"status":      c.Response().StatusCode(),
			"duration_ms": time.Since(start).Milliseconds(),
		}).Info("http request")
		return err
	}
}

// Recover converts panics into 500 responses.
func Recover() fiber.Handler {
	return func(c *fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				logrus.Errorf("panic recovered: %v", r)
				err = c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "internal server error"})
			}
		}()
		return c.Next()
	}
}

// SecureHeaders sets conservative security response headers.
func SecureHeaders() fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Referrer-Policy", "no-referrer")
		return c.Next()
	}
}

// RequestID ensures every request carries an X-Request-ID for tracing.
func RequestID() fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Get("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
		}
		c.Set("X-Request-ID", id)
		c.Locals("request_id", id)
		return c.Next()
	}
}

// CORS applies cross-origin headers and answers preflight requests. Set
// CORS_ALLOW_ORIGIN to restrict the allowed origin (defaults to *).
func CORS() fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set("Access-Control-Allow-Origin", corsOrigin())
		c.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-Request-ID")
		if c.Method() == fiber.MethodOptions {
			return c.SendStatus(fiber.StatusNoContent)
		}
		return c.Next()
	}
}

func corsOrigin() string {
	if origin := os.Getenv("CORS_ALLOW_ORIGIN"); origin != "" {
		return origin
	}
	return "*"
}
`
}

func kitFiberV2Handler(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler {
	return Handler{service: service}
}

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c *fiber.Ctx) error {
	page := utils.Atoi(c.Query("page"), 1)
	pageSize := utils.Atoi(c.Query("pageSize"), 20)
	items, total, err := h.service.List(c.Context(), Query{Page: page, PageSize: pageSize, Search: c.Query("search")})
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(page),
		PerPage:     int64(pageSize),
		TotalPage:   totalPages(total, pageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c *fiber.Ctx) error {
	var req %[4]s
	if err := c.BodyParser(&req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if err := validator.Struct(req); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	item := %[3]s{%[5]s}
	if err := h.service.Create(c.Context(), &item); err != nil {
		return respondError(c, err)
	}
	return c.Status(http.StatusCreated).JSON(api.APIResponse[%[3]s]{Success: true, Result: item})
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c *fiber.Ctx) error {
	item, err := h.service.Get(c.Context(), c.Params("id"))
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c *fiber.Ctx) error {
	var updates map[string]any
	if err := c.BodyParser(&updates); err != nil {
		return fail(c, http.StatusBadRequest, err.Error())
	}
	if len(updates) == 0 {
		return fail(c, http.StatusBadRequest, "no fields to update")
	}
	item, err := h.service.Update(c.Context(), c.Params("id"), updates)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIResponse[%[3]s]{Success: true, Result: *item})
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c *fiber.Ctx) error {
	if err := h.service.Delete(c.Context(), c.Params("id")); err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIMessage{Success: true, Message: "deleted"})
}

// respondError maps a service error to an HTTP response, translating a
// not-found sentinel to 404 and hiding any other internal error behind a
// generic 500 (the real error is logged, never returned to the client).
func respondError(c *fiber.Ctx, err error) error {
	if errors.Is(err, ErrNotFound) {
		return fail(c, http.StatusNotFound, "not found")
	}
	logrus.WithError(err).Error("%[2]s request failed")
	return fail(c, http.StatusInternalServerError, "internal server error")
}

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitFiberV2Router(domain string) string {
	return fmt.Sprintf(`package %s

import "github.com/gofiber/fiber/v2"

// SetRoutes attaches the resource endpoints to the router group, applying any
// group-scoped middleware passed by the caller.
func SetRoutes(router fiber.Router, h Handler, middlewares ...fiber.Handler) {
	for _, m := range middlewares {
		router.Use(m)
	}
	router.Get("/", h.List)
	router.Post("/", h.Create)
	router.Get("/:id", h.Get)
	router.Patch("/:id", h.Update)
	router.Delete("/:id", h.Delete)
}
`, domain)
}
