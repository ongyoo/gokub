package main

import (
	"context"

	"github.com/sirupsen/logrus"

	"github.com/acme/demo/config"
	"github.com/acme/demo/internal/app/events"
	"github.com/acme/demo/internal/example"
	db "github.com/acme/demo/pkg/database/postgresql"
	httpserver "github.com/acme/demo/pkg/httpserver/gin"
)

func main() {
	cfg := config.Load()

	database, err := db.Open(cfg.DatabaseDSN())
	if err != nil {
		logrus.Fatalf("connect database: %v", err)
	}

	server := httpserver.NewServer(cfg.Port)
	server.UseDefaults()
	server.RegisterHealth(func() error { return db.Ping(database) })
	server.RegisterSwagger()

	service := example.NewService(example.NewRepository(database), events.NewPublisherFromEnvOrNoop())
	if err := service.AutoMigrate(context.Background()); err != nil {
		logrus.Fatalf("migrate: %v", err)
	}
	example.SetRoutes(server.API().Group("/examples"), example.NewHandler(service))

	if err := server.Run(); err != nil {
		logrus.Fatalf("server: %v", err)
	}
}
