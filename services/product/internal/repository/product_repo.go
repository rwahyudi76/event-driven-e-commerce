package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
)

// ErrProductNotFound is returned when a product lookup yields no rows.
var ErrProductNotFound = errors.New("product not found")

// ErrInsufficientStock is returned when the available stock is less than requested.
var ErrInsufficientStock = errors.New("insufficient stock")

// ProductRepo handles all persistence for the products and inventory_logs tables.
type ProductRepo struct {
	db *pgxpool.Pool
}

// NewProductRepo returns a ready ProductRepo backed by the given pool.
func NewProductRepo(db *pgxpool.Pool) *ProductRepo {
	return &ProductRepo{db: db}
}

// DB exposes the underlying pool so consumers that need raw query access
// (e.g. StockConsumer querying inventory_logs) can use it directly.
func (r *ProductRepo) DB() *pgxpool.Pool {
	return r.db
}

// Create inserts a new product row and returns the DB-populated Product.
func (r *ProductRepo) Create(ctx context.Context, req *models.CreateProductRequest) (*models.Product, error) {
	const q = `
		INSERT INTO products (name, description, price, stock, category, images)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, description, price, stock, reserved, category, images, is_active, created_at, updated_at`

	images := req.Images
	if images == nil {
		images = []string{}
	}

	p := &models.Product{}
	err := r.db.QueryRow(ctx, q,
		req.Name, req.Description, req.Price, req.Stock, req.Category, images,
	).Scan(
		&p.ID, &p.Name, &p.Description, &p.Price, &p.Stock, &p.Reserved,
		&p.Category, &p.Images, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("ProductRepo.Create: %w", err)
	}

	// Log the initial stock as a restock entry.
	if p.Stock > 0 {
		_ = r.logInventory(ctx, p.ID, p.Stock, models.ReasonRestock, "")
	}

	return p, nil
}

// FindByID fetches a single active product by its UUID.
func (r *ProductRepo) FindByID(ctx context.Context, id string) (*models.Product, error) {
	const q = `
		SELECT id, name, description, price, stock, reserved, category, images, is_active, created_at, updated_at
		FROM products WHERE id = $1 AND is_active = TRUE`

	p := &models.Product{}
	err := r.db.QueryRow(ctx, q, id).Scan(
		&p.ID, &p.Name, &p.Description, &p.Price, &p.Stock, &p.Reserved,
		&p.Category, &p.Images, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrProductNotFound
		}
		return nil, fmt.Errorf("ProductRepo.FindByID: %w", err)
	}
	return p, nil
}

// List returns a paginated slice of active products.
// offset = (page-1) * pageSize.
func (r *ProductRepo) List(ctx context.Context, offset, limit int, category, search string) ([]*models.Product, int64, error) {
	// Build a WHERE clause dynamically depending on which filters are set.
	baseWhere := "WHERE is_active = TRUE"
	args := []any{}
	argIdx := 1

	if category != "" {
		baseWhere += fmt.Sprintf(" AND category = $%d", argIdx)
		args = append(args, category)
		argIdx++
	}
	if search != "" {
		baseWhere += fmt.Sprintf(" AND to_tsvector('english', name || ' ' || description) @@ plainto_tsquery($%d)", argIdx)
		args = append(args, search)
		argIdx++
	}

	countQ := "SELECT COUNT(*) FROM products " + baseWhere
	var total int64
	if err := r.db.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("ProductRepo.List count: %w", err)
	}

	listQ := fmt.Sprintf(`
		SELECT id, name, description, price, stock, reserved, category, images, is_active, created_at, updated_at
		FROM products %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`,
		baseWhere, argIdx, argIdx+1,
	)
	args = append(args, limit, offset)

	rows, err := r.db.Query(ctx, listQ, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("ProductRepo.List query: %w", err)
	}
	defer rows.Close()

	var products []*models.Product
	for rows.Next() {
		p := &models.Product{}
		if err := rows.Scan(
			&p.ID, &p.Name, &p.Description, &p.Price, &p.Stock, &p.Reserved,
			&p.Category, &p.Images, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("ProductRepo.List scan: %w", err)
		}
		products = append(products, p)
	}
	return products, total, rows.Err()
}

// Update applies non-nil fields from req to the product row.
func (r *ProductRepo) Update(ctx context.Context, id string, req *models.UpdateProductRequest) (*models.Product, error) {
	current, err := r.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Apply patch fields.
	if req.Name != nil {
		current.Name = *req.Name
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	if req.Price != nil {
		current.Price = *req.Price
	}
	if req.Stock != nil {
		current.Stock = *req.Stock
	}
	if req.Category != nil {
		current.Category = *req.Category
	}
	if req.Images != nil {
		current.Images = req.Images
	}

	const q = `
		UPDATE products
		SET name=$2, description=$3, price=$4, stock=$5, category=$6, images=$7
		WHERE id=$1 AND is_active=TRUE
		RETURNING id, name, description, price, stock, reserved, category, images, is_active, created_at, updated_at`

	p := &models.Product{}
	err = r.db.QueryRow(ctx, q,
		id, current.Name, current.Description, current.Price,
		current.Stock, current.Category, current.Images,
	).Scan(
		&p.ID, &p.Name, &p.Description, &p.Price, &p.Stock, &p.Reserved,
		&p.Category, &p.Images, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrProductNotFound
		}
		return nil, fmt.Errorf("ProductRepo.Update: %w", err)
	}
	return p, nil
}

// Delete soft-deletes a product by setting is_active = FALSE.
func (r *ProductRepo) Delete(ctx context.Context, id string) error {
	const q = `UPDATE products SET is_active = FALSE WHERE id = $1 AND is_active = TRUE`
	tag, err := r.db.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("ProductRepo.Delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrProductNotFound
	}
	return nil
}

// ReserveStock atomically decrements available stock and increments reserved
// using optimistic locking: WHERE stock >= quantity.
// Returns ErrInsufficientStock if the condition fails.
func (r *ProductRepo) ReserveStock(ctx context.Context, productID, orderID string, quantity int) error {
	const q = `
		UPDATE products
		SET stock    = stock    - $2,
		    reserved = reserved + $2
		WHERE id = $1 AND is_active = TRUE AND stock >= $2`

	tag, err := r.db.Exec(ctx, q, productID, quantity)
	if err != nil {
		return fmt.Errorf("ProductRepo.ReserveStock: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInsufficientStock
	}

	return r.logInventory(ctx, productID, -quantity, models.ReasonReserve, orderID)
}

// ReleaseStock returns reserved stock to the available pool (on order cancel).
func (r *ProductRepo) ReleaseStock(ctx context.Context, productID, orderID string, quantity int) error {
	const q = `
		UPDATE products
		SET stock    = stock    + $2,
		    reserved = reserved - $2
		WHERE id = $1 AND is_active = TRUE AND reserved >= $2`

	tag, err := r.db.Exec(ctx, q, productID, quantity)
	if err != nil {
		return fmt.Errorf("ProductRepo.ReleaseStock: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("ProductRepo.ReleaseStock: no rows updated for product %s", productID)
	}

	return r.logInventory(ctx, productID, quantity, models.ReasonRelease, orderID)
}

// logInventory writes a single row to inventory_logs. Errors here are non-fatal
// but callers may choose to log warnings.
func (r *ProductRepo) logInventory(ctx context.Context, productID string, change int, reason, orderID string) error {
	var orderIDParam any = nil
	if orderID != "" {
		orderIDParam = orderID
	}

	const q = `
		INSERT INTO inventory_logs (product_id, change, reason, order_id)
		VALUES ($1, $2, $3, $4)`

	if _, err := r.db.Exec(ctx, q, productID, change, reason, orderIDParam); err != nil {
		return fmt.Errorf("ProductRepo.logInventory: %w", err)
	}
	return nil
}
