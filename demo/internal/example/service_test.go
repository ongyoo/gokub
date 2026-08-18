package example

import (
	"context"
	"testing"
)

type memRepository struct {
	items map[string]*Example
}

func newMemRepository() *memRepository {
	return &memRepository{items: map[string]*Example{}}
}

func (r *memRepository) AutoMigrate(context.Context) error { return nil }

func (r *memRepository) List(_ context.Context, _ Query) ([]Example, int64, error) {
	out := make([]Example, 0, len(r.items))
	for _, item := range r.items {
		out = append(out, *item)
	}
	return out, int64(len(out)), nil
}

func (r *memRepository) Create(_ context.Context, item *Example) error {
	r.items[item.ID] = item
	return nil
}

func (r *memRepository) Get(_ context.Context, id string) (*Example, error) {
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return item, nil
}

func (r *memRepository) Update(_ context.Context, id string, _ map[string]any) (*Example, error) {
	item, ok := r.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return item, nil
}

func (r *memRepository) Delete(_ context.Context, id string) error {
	if _, ok := r.items[id]; !ok {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func TestServiceCreateAssignsIdentity(t *testing.T) {
	svc := NewService(newMemRepository(), nil)
	item := &Example{}
	if err := svc.Create(context.Background(), item); err != nil {
		t.Fatalf("create: %v", err)
	}
	if item.ID == "" {
		t.Fatal("expected generated identifier")
	}
	got, err := svc.Get(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ID != item.ID {
		t.Fatal("expected persisted item")
	}
}
