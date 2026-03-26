module gitlab.com/w11ga/event-driven-ecommerce/graphql

go 1.22

require (
	github.com/go-chi/chi/v5 v5.1.0
	github.com/graph-gophers/graphql-go v1.5.0
	github.com/prometheus/client_golang v1.19.1
	gitlab.com/w11ga/event-driven-ecommerce/shared v0.0.0
	go.uber.org/zap v1.27.0
)

require (
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/graph-gophers/graphql-transport-ws v0.0.2 // indirect
	github.com/gorilla/websocket v1.5.1 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/opentracing/opentracing-go v1.2.0 // indirect
	github.com/prometheus/client_model v0.6.1 // indirect
	github.com/prometheus/common v0.54.0 // indirect
	github.com/prometheus/procfs v0.15.1 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sys v0.21.0 // indirect
	google.golang.org/protobuf v1.34.2 // indirect
)

replace gitlab.com/w11ga/event-driven-ecommerce/shared => ../../shared
