package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"gitlab.com/w11ga/event-driven-ecommerce/shared/middleware"
	productcache "gitlab.com/w11ga/event-driven-ecommerce/product/internal/cache"
	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/models"
	"gitlab.com/w11ga/event-driven-ecommerce/product/internal/repository"
)

// ProductHandler handles HTTP requests for product CRUD.
type ProductHandler struct {
	repo   *repository.ProductRepo
	cache  *productcache.ProductCache
	logger *zap.Logger
}

// NewProductHandler returns a wired ProductHandler.
func NewProductHandler(
	repo *repository.ProductRepo,
	cache *productcache.ProductCache,
	logger *zap.Logger,
) *ProductHandler {
	return &ProductHandler{repo: repo, cache: cache, logger: logger}
}

// ListProducts handles GET /products with pagination and optional filters.
// Results are served from Redis cache when available.
func (h *ProductHandler) ListProducts(w http.ResponseWriter, r *http.Request) {
	q := parseListQuery(r)

	cacheKey := productcache.ListKey(q.Page, q.PageSize, q.Category, q.Search)
	if cached, ok := h.cache.Get(r.Context(), cacheKey); ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	offset := (q.Page - 1) * q.PageSize
	products, total, err := h.repo.List(r.Context(), offset, q.PageSize, q.Category, q.Search)
	if err != nil {
		h.logger.Error("list-products: db error", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	page := &models.ProductsPage{
		Data:       products,
		Page:       q.Page,
		PageSize:   q.PageSize,
		TotalCount: total,
	}
	h.cache.Set(r.Context(), cacheKey, page)
	writeJSON(w, http.StatusOK, page)
}

// GetProduct handles GET /products/:id.
// Served from cache when available; falls back to DB and re-populates.
func (h *ProductHandler) GetProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cacheKey := productcache.ProductKey(id)

	if cached, ok := h.cache.Get(r.Context(), cacheKey); ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	product, err := h.repo.FindByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		h.logger.Error("get-product: db error", zap.String("id", id), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.cache.Set(r.Context(), cacheKey, product)
	writeJSON(w, http.StatusOK, product)
}

// CreateProduct handles POST /products (admin only).
func (h *ProductHandler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}

	var req models.CreateProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || req.Price < 0 {
		writeError(w, http.StatusBadRequest, "name is required and price must be non-negative")
		return
	}

	product, err := h.repo.Create(r.Context(), &req)
	if err != nil {
		h.logger.Error("create-product: db error", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.logger.Info("product created", zap.String("id", product.ID), zap.String("name", product.Name))
	writeJSON(w, http.StatusCreated, product)
}

// UpdateProduct handles PUT /products/:id (admin only).
func (h *ProductHandler) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}

	id := chi.URLParam(r, "id")
	var req models.UpdateProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	product, err := h.repo.Update(r.Context(), id, &req)
	if err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		h.logger.Error("update-product: db error", zap.String("id", id), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	// Invalidate stale cache entries on write.
	h.cache.Delete(r.Context(), productcache.ProductKey(id))
	h.cache.DeletePattern(r.Context(), productcache.ListPattern())

	h.logger.Info("product updated", zap.String("id", id))
	writeJSON(w, http.StatusOK, product)
}

// DeleteProduct handles DELETE /products/:id (admin only).
func (h *ProductHandler) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}

	id := chi.URLParam(r, "id")
	if err := h.repo.Delete(r.Context(), id); err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		h.logger.Error("delete-product: db error", zap.String("id", id), zap.Error(err))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.cache.Delete(r.Context(), productcache.ProductKey(id))
	h.cache.DeletePattern(r.Context(), productcache.ListPattern())

	h.logger.Info("product deleted", zap.String("id", id))
	writeJSON(w, http.StatusOK, map[string]string{"message": "deleted"})
}

// ---- helpers ---------------------------------------------------------------

func parseListQuery(r *http.Request) models.ListProductsQuery {
	q := models.ListProductsQuery{Page: 1, PageSize: 20}
	if p := r.URL.Query().Get("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			q.Page = n
		}
	}
	if ps := r.URL.Query().Get("page_size"); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil && n > 0 && n <= 100 {
			q.PageSize = n
		}
	}
	q.Category = r.URL.Query().Get("category")
	q.Search = r.URL.Query().Get("search")
	return q
}

func isAdmin(r *http.Request) bool {
	return middleware.RoleFromContext(r.Context()) == "admin"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
