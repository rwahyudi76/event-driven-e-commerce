package models

import "time"

// Product is the domain entity stored in the products table.
type Product struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Price       float64   `json:"price"`
	Stock       int       `json:"stock"`
	Reserved    int       `json:"reserved,omitempty"` // internal field, omitted in public API
	Category    string    `json:"category"`
	Images      []string  `json:"images"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CreateProductRequest is the validated body for POST /products.
type CreateProductRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Price       float64  `json:"price"`
	Stock       int      `json:"stock"`
	Category    string   `json:"category"`
	Images      []string `json:"images"`
}

// UpdateProductRequest is the validated body for PUT /products/:id.
// All fields are optional — zero values are treated as "unchanged" by the handler.
type UpdateProductRequest struct {
	Name        *string  `json:"name"`
	Description *string  `json:"description"`
	Price       *float64 `json:"price"`
	Stock       *int     `json:"stock"`
	Category    *string  `json:"category"`
	Images      []string `json:"images"`
}

// ListProductsQuery holds pagination + filter parameters from the query string.
type ListProductsQuery struct {
	Page     int    // 1-based
	PageSize int    // default 20, max 100
	Category string
	Search   string
}

// ProductsPage is the paginated response envelope for GET /products.
type ProductsPage struct {
	Data       []*Product `json:"data"`
	Page       int        `json:"page"`
	PageSize   int        `json:"page_size"`
	TotalCount int64      `json:"total_count"`
}
