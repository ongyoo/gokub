package generator

import "fmt"

// frameworkImportPath is the HTTP framework's Go import path.
func frameworkImportPath(framework string) string {
	switch framework {
	case "fiber":
		return "github.com/gofiber/fiber/v3"
	case "fiber-v2":
		return "github.com/gofiber/fiber/v2"
	case "echo":
		return "github.com/labstack/echo/v4"
	default:
		return "github.com/gin-gonic/gin"
	}
}

// apiGroupType is the parent router-group type returned by Server.API().
func apiGroupType(framework string) string {
	switch framework {
	case "fiber", "fiber-v2":
		return "fiber.Router"
	case "echo":
		return "*echo.Group"
	default:
		return "*gin.RouterGroup"
	}
}

// middlewareType is the framework's route-middleware type.
func middlewareType(framework string) string {
	switch framework {
	case "fiber", "fiber-v2":
		return "fiber.Handler"
	case "echo":
		return "echo.MiddlewareFunc"
	default:
		return "gin.HandlerFunc"
	}
}

// dbTypeInfo returns the concrete database handle type and its driver import
// path. Both are empty for a database-less (in-memory) project.
func dbTypeInfo(database string) (paramType, importLine string) {
	switch database {
	case "mongodb":
		return "*mongo.Database", `"go.mongodb.org/mongo-driver/mongo"`
	case "pgx":
		return "*pgxpool.Pool", `"github.com/jackc/pgx/v5/pgxpool"`
	case "none":
		return "", ""
	default:
		return "*gorm.DB", `"gorm.io/gorm"`
	}
}

// kitDepsFile returns internal/app/deps.go: the shared dependency bundle passed
// to every module's Register. It holds the database handle (omitted for a
// database-less project) and one event publisher reused across modules.
func kitDepsFile(module, database string) string {
	dbType, dbImport := dbTypeInfo(database)
	if dbType == "" {
		return fmt.Sprintf(`package app

import "%[1]s/internal/app/events"

// Deps carries the shared dependencies every module needs.
type Deps struct {
	Publisher events.Publisher
}

// NewDeps builds the shared dependencies, creating a single event publisher
// reused by every module.
func NewDeps() Deps {
	return Deps{Publisher: events.NewPublisherFromEnvOrNoop()}
}
`, module)
	}
	return fmt.Sprintf(`package app

import (
	%[2]s

	"%[1]s/internal/app/events"
)

// Deps carries the shared dependencies every module needs.
type Deps struct {
	DB        %[3]s
	Publisher events.Publisher
}

// NewDeps builds the shared dependencies, creating a single event publisher
// reused by every module.
func NewDeps(db %[3]s) Deps {
	return Deps{DB: db, Publisher: events.NewPublisherFromEnvOrNoop()}
}
`, module, dbImport, dbType)
}

// kitWireFile returns wire.go: a Register that builds the module's repository,
// service, and routes and mounts them under an API group using the shared app
// dependencies. main stays a one-liner per domain and route middleware is
// passed through as mw.
func kitWireFile(module, framework, domain, typeName, database string) string {
	groupType := apiGroupType(framework)
	mwType := middlewareType(framework)

	repoArg := "deps.DB"
	if database == "none" {
		repoArg = ""
	}

	imports := "\t\"context\"\n\n\t\"" + frameworkImportPath(framework) + "\"\n\n\t\"" + module + "/internal/app\"\n"

	return fmt.Sprintf(`package %[1]s

import (
%[2]s)

// Register builds the %[3]s module — repository, service, and routes — and
// mounts it under the given API group using the shared app dependencies. Pass
// any route-scoped middleware (for example RequireAuth) as mw.
func Register(api %[4]s, deps app.Deps, mw ...%[5]s) error {
	service := NewService(NewRepository(%[6]s), deps.Publisher)
	if err := service.AutoMigrate(context.Background()); err != nil {
		return err
	}
	SetRoutes(api.Group("/%[7]s"), NewHandler(service), mw...)
	return nil
}
`, domain, imports, typeName, groupType, mwType, repoArg, Pluralize(domain))
}
