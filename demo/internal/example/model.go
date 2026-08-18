package example

import "time"

// Example is the domain entity persisted by this module.
type Example struct {
	ID        string    `json:"id" gorm:"type:uuid;primaryKey"`
	Name      string    `json:"name" gorm:"not null"`
	Price     float64   `json:"price" gorm:"not null"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Query captures listing, filtering, and pagination options.
type Query struct {
	Page     int
	PageSize int
	Search   string
}

// exampleRequest is the validated write payload for create and update handlers.
type exampleRequest struct {
	Name  string  `json:"name" validate:"required,min=2,max=120"`
	Price float64 `json:"price" validate:"gte=0"`
}
