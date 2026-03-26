package config

import (
	"fmt"
	"os"
	"strconv"
)

// ---- Per-service config structs -------------------------------------------

// GatewayConfig holds configuration for the API Gateway service.
type GatewayConfig struct {
	Port           string
	JWTSecret      string
	UserServiceURL string
	ProductServiceURL string
	OrderServiceURL   string
	PaymentServiceURL string
	RedisURL       string
}

// UserConfig holds configuration for the User service.
type UserConfig struct {
	Port        string
	DatabaseURL string
	JWTSecret   string
	RedisURL    string
	RabbitMQURL string
}

// ProductConfig holds configuration for the Product service.
type ProductConfig struct {
	Port        string
	DatabaseURL string
	RedisURL    string
	RabbitMQURL string
}

// OrderConfig holds configuration for the Order service.
type OrderConfig struct {
	Port        string
	DatabaseURL string
	RedisURL    string
	RabbitMQURL string
}

// PaymentConfig holds configuration for the Payment service.
type PaymentConfig struct {
	Port        string
	DatabaseURL string
	RedisURL    string
	RabbitMQURL string
}

// NotificationConfig holds configuration for the Notification service.
type NotificationConfig struct {
	Port        string
	RabbitMQURL string
	SMTPHost    string
	SMTPPort    int
	SMTPUser    string
	SMTPPass    string
	FromEmail   string
}

// ---- Loaders ---------------------------------------------------------------

// LoadGateway reads GatewayConfig from environment variables.
func LoadGateway() (*GatewayConfig, error) {
	cfg := &GatewayConfig{
		Port:              getEnv("GATEWAY_PORT", "8080"),
		JWTSecret:         mustEnv("JWT_SECRET"),
		UserServiceURL:    getEnv("USER_SERVICE_URL", "http://user-service:8001"),
		ProductServiceURL: getEnv("PRODUCT_SERVICE_URL", "http://product-service:8002"),
		OrderServiceURL:   getEnv("ORDER_SERVICE_URL", "http://order-service:8003"),
		PaymentServiceURL: getEnv("PAYMENT_SERVICE_URL", "http://payment-service:8004"),
		RedisURL:          getEnv("REDIS_URL", "redis://redis:6379"),
	}
	return cfg, validate(cfg.JWTSecret, "JWT_SECRET")
}

// LoadUser reads UserConfig from environment variables.
func LoadUser() (*UserConfig, error) {
	cfg := &UserConfig{
		Port:        getEnv("USER_SERVICE_PORT", "8001"),
		DatabaseURL: mustEnv("USER_DATABASE_URL"),
		JWTSecret:   mustEnv("JWT_SECRET"),
		RedisURL:    getEnv("REDIS_URL", "redis://redis:6379"),
		RabbitMQURL: getEnv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
	}
	return cfg, validate(cfg.DatabaseURL, "USER_DATABASE_URL")
}

// LoadProduct reads ProductConfig from environment variables.
func LoadProduct() (*ProductConfig, error) {
	cfg := &ProductConfig{
		Port:        getEnv("PRODUCT_SERVICE_PORT", "8002"),
		DatabaseURL: mustEnv("PRODUCT_DATABASE_URL"),
		RedisURL:    getEnv("REDIS_URL", "redis://redis:6379"),
		RabbitMQURL: getEnv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
	}
	return cfg, validate(cfg.DatabaseURL, "PRODUCT_DATABASE_URL")
}

// LoadOrder reads OrderConfig from environment variables.
func LoadOrder() (*OrderConfig, error) {
	cfg := &OrderConfig{
		Port:        getEnv("ORDER_SERVICE_PORT", "8003"),
		DatabaseURL: mustEnv("ORDER_DATABASE_URL"),
		RedisURL:    getEnv("REDIS_URL", "redis://redis:6379"),
		RabbitMQURL: getEnv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
	}
	return cfg, validate(cfg.DatabaseURL, "ORDER_DATABASE_URL")
}

// LoadPayment reads PaymentConfig from environment variables.
func LoadPayment() (*PaymentConfig, error) {
	cfg := &PaymentConfig{
		Port:        getEnv("PAYMENT_SERVICE_PORT", "8004"),
		DatabaseURL: mustEnv("PAYMENT_DATABASE_URL"),
		RedisURL:    getEnv("REDIS_URL", "redis://redis:6379"),
		RabbitMQURL: getEnv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
	}
	return cfg, validate(cfg.DatabaseURL, "PAYMENT_DATABASE_URL")
}

// LoadNotification reads NotificationConfig from environment variables.
func LoadNotification() (*NotificationConfig, error) {
	smtpPort, _ := strconv.Atoi(getEnv("SMTP_PORT", "587"))
	cfg := &NotificationConfig{
		Port:        getEnv("NOTIFICATION_SERVICE_PORT", "8005"),
		RabbitMQURL: getEnv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
		SMTPHost:    getEnv("SMTP_HOST", ""),
		SMTPPort:    smtpPort,
		SMTPUser:    getEnv("SMTP_USER", ""),
		SMTPPass:    getEnv("SMTP_PASS", ""),
		FromEmail:   getEnv("FROM_EMAIL", "noreply@example.com"),
	}
	return cfg, nil
}

// ---- Helpers ---------------------------------------------------------------

func getEnv(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

func mustEnv(key string) string {
	return os.Getenv(key) // empty string returned; validate() catches it
}

func validate(val, name string) error {
	if val == "" {
		return fmt.Errorf("config: required environment variable %q is not set", name)
	}
	return nil
}
