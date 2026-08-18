package example

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/acme/demo/internal/app/events"
)

//go:generate mockgen -destination=./mocks/service_mock.go -package=mocks -source=service.go Service

// Service is the business API for the Example module.
type Service interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]Example, int64, error)
	Create(ctx context.Context, item *Example) error
	Get(ctx context.Context, id string) (*Example, error)
	Update(ctx context.Context, id string, updates map[string]any) (*Example, error)
	Delete(ctx context.Context, id string) error
}

type service struct {
	repo      Repository
	publisher events.Publisher
}

// NewService wires a Service to its repository and event publisher.
func NewService(repo Repository, publisher events.Publisher) Service {
	if publisher == nil {
		publisher = events.NewNoopPublisher()
	}
	return &service{repo: repo, publisher: publisher}
}

func (s *service) AutoMigrate(ctx context.Context) error { return s.repo.AutoMigrate(ctx) }

func (s *service) List(ctx context.Context, q Query) ([]Example, int64, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 100 {
		q.PageSize = 20
	}
	return s.repo.List(ctx, q)
}

func (s *service) Create(ctx context.Context, item *Example) error {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	if err := s.repo.Create(ctx, item); err != nil {
		return err
	}
	_ = s.publisher.Publish(ctx, "example.created", item)
	return nil
}

func (s *service) Get(ctx context.Context, id string) (*Example, error) {
	return s.repo.Get(ctx, id)
}

func (s *service) Update(ctx context.Context, id string, updates map[string]any) (*Example, error) {
	item, err := s.repo.Update(ctx, id, updates)
	if err == nil {
		_ = s.publisher.Publish(ctx, "example.updated", item)
	}
	return item, err
}

func (s *service) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	_ = s.publisher.Publish(ctx, "example.deleted", map[string]string{"id": id})
	return nil
}
