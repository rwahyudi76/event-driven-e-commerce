package internal

import (
	"context"
	"fmt"

	"go.uber.org/zap"
)

// ---- Root resolver ---------------------------------------------------------

// Resolver is the root GraphQL resolver. It delegates every field to the
// downstream microservices via ServiceClient.
type Resolver struct {
	client *ServiceClient
	log    *zap.Logger
}

// NewResolver constructs the root Resolver.
func NewResolver(client *ServiceClient, log *zap.Logger) *Resolver {
	return &Resolver{client: client, log: log}
}

// ---- Query resolvers -------------------------------------------------------

// Me resolves Query.me — returns the authenticated user's profile.
func (r *Resolver) Me(ctx context.Context) (*UserResolver, error) {
	var u userDTO
	if err := r.client.get(ctx, "user", "/me", &u); err != nil {
		r.log.Warn("graphql: me resolver failed", zap.Error(err))
		return nil, err
	}
	return &UserResolver{u}, nil
}

// Products resolves Query.products with optional pagination.
func (r *Resolver) Products(ctx context.Context, args struct {
	Page  *int32
	Limit *int32
}) (*ProductPageResolver, error) {
	page := int32(1)
	limit := int32(20)
	if args.Page != nil {
		page = *args.Page
	}
	if args.Limit != nil {
		limit = *args.Limit
	}

	var page_dto productPageDTO
	if err := r.client.get(ctx, "product",
		fmt.Sprintf("/?page=%d&limit=%d", page, limit), &page_dto); err != nil {
		return nil, err
	}
	return &ProductPageResolver{page_dto}, nil
}

// Product resolves Query.product(id).
func (r *Resolver) Product(ctx context.Context, args struct{ ID string }) (*ProductResolver, error) {
	var p productDTO
	if err := r.client.get(ctx, "product", "/"+args.ID, &p); err != nil {
		return nil, err
	}
	return &ProductResolver{p}, nil
}

// Orders resolves Query.orders — returns the caller's orders.
func (r *Resolver) Orders(ctx context.Context) ([]*OrderResolver, error) {
	var list []orderDTO
	if err := r.client.get(ctx, "order", "/", &list); err != nil {
		return nil, err
	}
	var result []*OrderResolver
	for _, o := range list {
		o := o
		result = append(result, &OrderResolver{o})
	}
	return result, nil
}

// Order resolves Query.order(id).
func (r *Resolver) Order(ctx context.Context, args struct{ ID string }) (*OrderResolver, error) {
	var o orderDTO
	if err := r.client.get(ctx, "order", "/"+args.ID, &o); err != nil {
		return nil, err
	}
	return &OrderResolver{o}, nil
}

// ---- Mutation resolvers ----------------------------------------------------

// CreateOrder resolves Mutation.createOrder.
func (r *Resolver) CreateOrder(ctx context.Context, args struct {
	Items []orderItemInputDTO
}) (*OrderResolver, error) {
	body := map[string]any{"items": args.Items}
	var o orderDTO
	if err := r.client.post(ctx, "order", "/", body, &o); err != nil {
		return nil, err
	}
	return &OrderResolver{o}, nil
}

// Login resolves Mutation.login.
func (r *Resolver) Login(ctx context.Context, args struct {
	Email    string
	Password string
}) (*AuthResponseResolver, error) {
	body := map[string]string{"email": args.Email, "password": args.Password}
	var resp authResponseDTO
	if err := r.client.post(ctx, "user", "/login", body, &resp); err != nil {
		return nil, err
	}
	return &AuthResponseResolver{resp}, nil
}

// ---- DTOs ------------------------------------------------------------------

type userDTO struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type productDTO struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Price       float64 `json:"price"`
	Stock       int     `json:"stock"`
	CreatedAt   string  `json:"created_at"`
}

type productPageDTO struct {
	Products []productDTO `json:"products"`
	Page     int32        `json:"page"`
	Limit    int32        `json:"limit"`
	Total    int32        `json:"total"`
}

type orderDTO struct {
	ID          string        `json:"id"`
	UserID      string        `json:"user_id"`
	Status      string        `json:"status"`
	TotalAmount float64       `json:"total_amount"`
	Items       []orderItemDTO `json:"items"`
	CreatedAt   string        `json:"created_at"`
}

type orderItemDTO struct {
	ProductID string  `json:"product_id"`
	Quantity  int32   `json:"quantity"`
	Price     float64 `json:"price"`
}

type orderItemInputDTO struct {
	ProductID string  `json:"product_id"`
	Quantity  int32   `json:"quantity"`
	Price     float64 `json:"price"`
}

type authResponseDTO struct {
	Token     string  `json:"token"`
	ExpiresIn int32   `json:"expires_in"`
	User      userDTO `json:"user"`
}

// ---- Field resolvers -------------------------------------------------------

type UserResolver struct{ u userDTO }

func (r *UserResolver) ID() string        { return r.u.ID }
func (r *UserResolver) Email() string     { return r.u.Email }
func (r *UserResolver) Name() string      { return r.u.Name }
func (r *UserResolver) CreatedAt() string { return r.u.CreatedAt }

type ProductResolver struct{ p productDTO }

func (r *ProductResolver) ID() string          { return r.p.ID }
func (r *ProductResolver) Name() string        { return r.p.Name }
func (r *ProductResolver) Description() string { return r.p.Description }
func (r *ProductResolver) Price() float64      { return r.p.Price }
func (r *ProductResolver) Stock() int32        { return int32(r.p.Stock) }
func (r *ProductResolver) CreatedAt() string   { return r.p.CreatedAt }

type ProductPageResolver struct{ pp productPageDTO }

func (r *ProductPageResolver) Products() []*ProductResolver {
	res := make([]*ProductResolver, len(r.pp.Products))
	for i, p := range r.pp.Products {
		p := p
		res[i] = &ProductResolver{p}
	}
	return res
}
func (r *ProductPageResolver) Page() int32  { return r.pp.Page }
func (r *ProductPageResolver) Limit() int32 { return r.pp.Limit }
func (r *ProductPageResolver) Total() int32 { return r.pp.Total }

type OrderItemResolver struct{ i orderItemDTO }

func (r *OrderItemResolver) ProductId() string { return r.i.ProductID }
func (r *OrderItemResolver) Quantity() int32   { return r.i.Quantity }
func (r *OrderItemResolver) Price() float64    { return r.i.Price }

type OrderResolver struct{ o orderDTO }

func (r *OrderResolver) ID() string          { return r.o.ID }
func (r *OrderResolver) UserId() string      { return r.o.UserID }
func (r *OrderResolver) Status() string      { return r.o.Status }
func (r *OrderResolver) TotalAmount() float64 { return r.o.TotalAmount }
func (r *OrderResolver) CreatedAt() string   { return r.o.CreatedAt }
func (r *OrderResolver) Items() []*OrderItemResolver {
	res := make([]*OrderItemResolver, len(r.o.Items))
	for i, it := range r.o.Items {
		it := it
		res[i] = &OrderItemResolver{it}
	}
	return res
}

type AuthResponseResolver struct{ ar authResponseDTO }

func (r *AuthResponseResolver) Token() string         { return r.ar.Token }
func (r *AuthResponseResolver) ExpiresIn() int32      { return r.ar.ExpiresIn }
func (r *AuthResponseResolver) User() *UserResolver   { return &UserResolver{r.ar.User} }
