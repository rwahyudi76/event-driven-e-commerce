# ---- Build stage ----------------------------------------------------------
FROM golang:1.22-alpine AS builder

# hadolint ignore=DL3018
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /build

COPY shared/ /shared/
COPY services/payment/ .

RUN go mod download \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-w -s" -o /payment-service ./cmd/main.go

# ---- Runtime stage --------------------------------------------------------
FROM scratch

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=builder /payment-service /payment-service

EXPOSE 8004

ENTRYPOINT ["/payment-service"]
