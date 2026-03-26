package internal

// SchemaString is the full GraphQL SDL used by graph-gophers/graphql-go.
const SchemaString = `
	schema {
		query:    Query
		mutation: Mutation
	}

	type Query {
		me: User
		products(page: Int, limit: Int): ProductPage!
		product(id: ID!): Product
		orders: [Order!]!
		order(id: ID!): Order
	}

	type Mutation {
		createOrder(items: [OrderItemInput!]!): Order!
		login(email: String!, password: String!): AuthResponse!
	}

	# ---- User ---------------------------------------------------------------

	type User {
		id:        ID!
		email:     String!
		name:      String!
		createdAt: String!
	}

	# ---- Product ------------------------------------------------------------

	type ProductPage {
		products: [Product!]!
		page:     Int!
		limit:    Int!
		total:    Int!
	}

	type Product {
		id:          ID!
		name:        String!
		description: String!
		price:       Float!
		stock:       Int!
		createdAt:   String!
	}

	# ---- Order --------------------------------------------------------------

	type Order {
		id:          ID!
		userId:      ID!
		status:      String!
		totalAmount: Float!
		items:       [OrderItem!]!
		createdAt:   String!
	}

	type OrderItem {
		productId: ID!
		quantity:  Int!
		price:     Float!
	}

	input OrderItemInput {
		productId: ID!
		quantity:  Int!
		price:     Float!
	}

	# ---- Auth ---------------------------------------------------------------

	type AuthResponse {
		token:     String!
		expiresIn: Int!
		user:      User!
	}
`
