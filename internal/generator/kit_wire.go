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

// kitWireFile returns wire.go: a Register that builds the module's repository,
// service, and routes and mounts them under an API group. main stays a
// one-liner per domain and route middleware is passed through as mw.
func kitWireFile(module, framework, domain, typeName, database string) string {
	groupType := apiGroupType(framework)
	mwType := middlewareType(framework)
	dbType, dbImport := dbTypeInfo(database)

	imports := "\t\"context\"\n\n\t\"" + frameworkImportPath(framework) + "\"\n"
	if dbImport != "" {
		imports += "\t" + dbImport + "\n"
	}
	imports += "\n\t\"" + module + "/internal/app/events\"\n"

	dbParam := ""
	repoArg := ""
	if dbType != "" {
		dbParam = "database " + dbType + ", "
		repoArg = "database"
	}

	return fmt.Sprintf(`package %[1]s

import (
%[2]s)

// Register builds the %[3]s module — repository, service, and routes — and
// mounts it under the given API group. Pass any route-scoped middleware (for
// example RequireAuth) as mw.
func Register(api %[4]s, %[5]spublisher events.Publisher, mw ...%[6]s) error {
	service := NewService(NewRepository(%[7]s), publisher)
	if err := service.AutoMigrate(context.Background()); err != nil {
		return err
	}
	SetRoutes(api.Group("/%[1]ss"), NewHandler(service), mw...)
	return nil
}
`, domain, imports, typeName, groupType, dbParam, mwType, repoArg)
}
