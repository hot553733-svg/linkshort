// Package config читает настройки приложения из переменных окружения.
package config

import (
	"os"
	"strconv"
)

type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	RabbitURL    string
	BaseURL      string
	VisitLogPath string
	Workers      int
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func Load() Config {
	workers, err := strconv.Atoi(getenv("WORKERS", "4"))
	if err != nil || workers < 1 {
		workers = 4
	}
	return Config{
		HTTPAddr:     getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:  getenv("DATABASE_URL", "postgres://linkshort:linkshort@localhost:5432/linkshort?sslmode=disable"),
		RabbitURL:    getenv("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/"),
		BaseURL:      getenv("BASE_URL", "http://localhost:8080"),
		VisitLogPath: getenv("VISIT_LOG_PATH", "data/visits.log"),
		Workers:      workers,
	}
}
