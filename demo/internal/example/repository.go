package example

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// ErrNotFound is returned when a Example does not exist.
var ErrNotFound = errors.New("example not found")

// Repository is the persistence port for Example entities.
type Repository interface {
	AutoMigrate(ctx context.Context) error
	List(ctx context.Context, q Query) ([]Example, int64, error)
	Create(ctx context.Context, item *Example) error
	Get(ctx context.Context, id string) (*Example, error)
	Update(ctx context.Context, id string, updates map[string]any) (*Example, error)
	Delete(ctx context.Context, id string) error
}

type repository struct {
	db *gorm.DB
}

// NewRepository returns a gorm-backed Repository.
func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

func (r *repository) AutoMigrate(ctx context.Context) error {
	return r.db.WithContext(ctx).AutoMigrate(&Example{})
}

func (r *repository) List(ctx context.Context, q Query) ([]Example, int64, error) {
	tx := r.db.WithContext(ctx).Model(&Example{})
	if q.Search != "" {
		tx = tx.Where("name ILIKE ?", "%"+q.Search+"%")
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []Example
	if err := tx.Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *repository) Create(ctx context.Context, item *Example) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *repository) Get(ctx context.Context, id string) (*Example, error) {
	var item Example
	if err := r.db.WithContext(ctx).First(&item, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &item, nil
}

func (r *repository) Update(ctx context.Context, id string, updates map[string]any) (*Example, error) {
	if err := r.db.WithContext(ctx).Model(&Example{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func (r *repository) Delete(ctx context.Context, id string) error {
	tx := r.db.WithContext(ctx).Delete(&Example{}, "id = ?", id)
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
