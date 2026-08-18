package generator

import (
	"fmt"
	"strings"
)

// kitNoneConfigFile returns a config package for a project with no database.
func kitNoneConfigFile() string {
	return `package config

import (
	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/sirupsen/logrus"
)

// Config holds runtime configuration loaded from the environment.
type Config struct {
	AppEnv   string ` + tick + `envconfig:"APP_ENV" default:"local"` + tick + `
	Port     string ` + tick + `envconfig:"PORT" default:"8080"` + tick + `
	LogLevel string ` + tick + `envconfig:"LOG_LEVEL" default:"debug"` + tick + `
}

// Load reads configuration from a local .env file (when present) and the
// environment, then configures logging.
func Load() Config {
	// Best-effort: load .env for local development. Real environment variables
	// always take precedence and a missing file is not an error.
	_ = godotenv.Load()
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		logrus.Fatalf("load config: %v", err)
	}
	if level, err := logrus.ParseLevel(cfg.LogLevel); err == nil {
		logrus.SetLevel(level)
	}
	return cfg
}
`
}

// kitNoneRepositoryFile returns an in-memory Repository implementation used when
// the project is generated without a database.
func kitNoneRepositoryFile(pkg, typeName string, fields []Field) string {
	timeImport := ""
	for _, f := range fields {
		if f.GoType == "time.Time" {
			timeImport = "\t\"time\"\n"
			break
		}
	}
	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
%[5]s)

// ErrNotFound is returned when a %[2]s does not exist.
var ErrNotFound = errors.New("%[1]s not found")

// Repository is the persistence port for %[2]s entities.
type Repository interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]%[2]s, int64, error)
	Create(ctx context.Context, item *%[2]s) error
	Get(ctx context.Context, id string) (*%[2]s, error)
	Update(ctx context.Context, id string, updates map[string]any) (*%[2]s, error)
	Delete(ctx context.Context, id string) error
}

type repository struct {
	mu    sync.RWMutex
	items map[string]%[2]s
}

// NewRepository returns an in-memory Repository. Data does not survive restarts;
// swap it for a database-backed store when you need persistence.
func NewRepository() Repository {
	return &repository{items: make(map[string]%[2]s)}
}

func (r *repository) AutoMigrate(context.Context) error { return nil }

func (r *repository) List(_ context.Context, q Query) ([]%[2]s, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	all := make([]%[2]s, 0, len(r.items))
	for _, item := range r.items {
		if q.Search != "" && !matchesSearch(item, q.Search) {
			continue
		}
		all = append(all, item)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	total := int64(len(all))
	start := (q.Page - 1) * q.PageSize
	if start < 0 || start > len(all) {
		start = len(all)
	}
	end := start + q.PageSize
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

func (r *repository) Create(_ context.Context, item *%[2]s) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[item.ID] = *item
	return nil
}

func (r *repository) Get(_ context.Context, id string) (*%[2]s, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &item, nil
}

func (r *repository) Update(_ context.Context, id string, updates map[string]any) (*%[2]s, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
%[3]s
	r.items[id] = item
	return &item, nil
}

func (r *repository) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func matchesSearch(item %[2]s, term string) bool {
	return strings.Contains(strings.ToLower(searchable(item)), strings.ToLower(term))
}
%[4]s
`, pkg, typeName, memApplyMap(fields), searchableFunc(typeName, fields), timeImport)
}

// kitMakefileNone returns a Makefile for a database-less project (no compose or
// migration targets).
func kitMakefileNone(service string) string {
	return fmt.Sprintf(`SCORE_MIN ?= 80

.PHONY: run dev test build fmt vet lint docs tidy doctor score graph graph-check

run:
	go run ./cmd/%[1]s

## dev: run the service locally
dev:
	go run ./cmd/%[1]s

test:
	go test -race -cover ./...

build:
	go build ./...

fmt:
	gofmt -w $$(find cmd internal pkg config -name '*.go')

vet:
	go vet ./...

lint:
	golangci-lint run ./...

## docs: generate Swagger docs from the handler annotations (needs the swag CLI)
docs:
	swag init -g cmd/%[1]s/main.go -o docs

tidy:
	go mod tidy

doctor:
	gokub doctor

score:
	gokub score --fail-under $(SCORE_MIN)

graph:
	gokub graph

graph-check:
	gokub graph --check
`, service)
}

// kitMainFileNone returns the cmd/<service>/main.go for a database-less project.
func kitMainFileNone(module, framework, domain string) string {
	switch framework {
	case "fiber":
		return fmt.Sprintf(`package main

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/app/events"
	"%[1]s/internal/%[2]s"
	httpserver "%[1]s/pkg/httpserver/fiber"
	middleware "%[1]s/pkg/middleware/fiber"
	"%[1]s/pkg/swagger"
)

func main() {
	cfg := config.Load()

	service := %[2]s.NewService(%[2]s.NewRepository(), events.NewPublisherFromEnvOrNoop())
	handler := %[2]s.NewHandler(service)

	server := httpserver.NewServer(cfg.Port)
	server.App.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
	server.App.Get("/health/live", func(c fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	server.App.Get("/health/ready", func(c fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	server.App.Get("/swagger", func(c fiber.Ctx) error { return c.Type("html").Send([]byte(swagger.Page)) })
	server.App.Get("/swagger/doc.json", func(c fiber.Ctx) error { return c.Type("json").Send(swagger.Spec()) })

	api := server.App.Group("/api")
	%[2]s.SetRoutes(api.Group("/%[2]ss"), handler)

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %%v", err)
	}
}
`, module, domain)
	case "fiber-v2":
		return fmt.Sprintf(`package main

import (
	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/app/events"
	"%[1]s/internal/%[2]s"
	httpserver "%[1]s/pkg/httpserver/fiber-v2"
	middleware "%[1]s/pkg/middleware/fiber-v2"
	"%[1]s/pkg/swagger"
)

func main() {
	cfg := config.Load()

	service := %[2]s.NewService(%[2]s.NewRepository(), events.NewPublisherFromEnvOrNoop())
	handler := %[2]s.NewHandler(service)

	server := httpserver.NewServer(cfg.Port)
	server.App.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
	server.App.Get("/health/live", func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	server.App.Get("/health/ready", func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	server.App.Get("/swagger", func(c *fiber.Ctx) error { return c.Type("html").Send([]byte(swagger.Page)) })
	server.App.Get("/swagger/doc.json", func(c *fiber.Ctx) error { return c.Type("json").Send(swagger.Spec()) })

	api := server.App.Group("/api")
	%[2]s.SetRoutes(api.Group("/%[2]ss"), handler)

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %%v", err)
	}
}
`, module, domain)
	case "echo":
		return fmt.Sprintf(`package main

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/app/events"
	"%[1]s/internal/%[2]s"
	httpserver "%[1]s/pkg/httpserver/echo"
	middleware "%[1]s/pkg/middleware/echo"
	"%[1]s/pkg/swagger"
)

func main() {
	cfg := config.Load()

	service := %[2]s.NewService(%[2]s.NewRepository(), events.NewPublisherFromEnvOrNoop())
	handler := %[2]s.NewHandler(service)

	server := httpserver.NewServer(cfg.Port)
	server.Echo.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
	server.Echo.GET("/health/live", func(c echo.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) })
	server.Echo.GET("/health/ready", func(c echo.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) })
	server.Echo.GET("/swagger", func(c echo.Context) error { return c.HTML(http.StatusOK, swagger.Page) })
	server.Echo.GET("/swagger/doc.json", func(c echo.Context) error { return c.JSONBlob(http.StatusOK, swagger.Spec()) })

	api := server.Echo.Group("/api")
	%[2]s.SetRoutes(api.Group("/%[2]ss"), handler)

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %%v", err)
	}
}
`, module, domain)
	default: // gin
		return fmt.Sprintf(`package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"%[1]s/config"
	"%[1]s/internal/app/events"
	"%[1]s/internal/%[2]s"
	httpserver "%[1]s/pkg/httpserver/gin"
	middleware "%[1]s/pkg/middleware/gin"
	"%[1]s/pkg/swagger"
)

func main() {
	cfg := config.Load()

	service := %[2]s.NewService(%[2]s.NewRepository(), events.NewPublisherFromEnvOrNoop())
	handler := %[2]s.NewHandler(service)

	server := httpserver.NewServer(cfg.Port)
	server.Router.Use(middleware.Recover(), middleware.RequestID(), middleware.SecureHeaders(), middleware.CORS(), middleware.RequestLogger())
	server.Router.GET("/health/live", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	server.Router.GET("/health/ready", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	server.Router.GET("/swagger", func(c *gin.Context) { c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swagger.Page)) })
	server.Router.GET("/swagger/doc.json", func(c *gin.Context) { c.Data(http.StatusOK, "application/json", swagger.Spec()) })

	api := server.Router.Group("/api")
	%[2]s.SetRoutes(api.Group("/%[2]ss"), handler)

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %%v", err)
	}
}
`, module, domain)
	}
}

// memApplyMap renders the "apply updates map to item" block for the in-memory
// Update, reusing the same coercion rules as the pgx repository.
func memApplyMap(fields []Field) string {
	return pgxApplyMap(fields)
}

// searchableFunc renders a helper returning the concatenated searchable text of
// an item (its free-text string columns).
func searchableFunc(typeName string, fields []Field) string {
	var parts []string
	for _, f := range fields {
		if f.GoType == "string" && f.Refs == "" {
			parts = append(parts, "item."+f.Name)
		}
	}
	body := `""`
	if len(parts) > 0 {
		body = strings.Join(parts, " + \" \" + ")
	}
	return fmt.Sprintf("\nfunc searchable(item %s) string {\n\treturn %s\n}", typeName, body)
}
