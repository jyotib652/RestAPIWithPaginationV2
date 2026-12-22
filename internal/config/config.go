package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// type Config struct {
// 	Env      string
// 	LogLevel string
// 	Server   ServerConfig
// 	Database DatabaseConfig
// 	CORS     CORSConfig
// }

// type ServerConfig struct {
// 	Port         string
// 	ReadTimeout  time.Duration
// 	WriteTimeout time.Duration
// 	IdleTimeout  time.Duration
// }

// type DatabaseConfig struct {
// 	DSN             string
// 	MaxConns        int32
// 	MinConns        int32
// 	MaxConnLifetime time.Duration
// 	MaxConnIdleTime time.Duration
// }

// type CORSConfig struct {
// 	AllowedOrigins []string
// }

// func Load() (*Config, error) {
// 	_ = godotenv.Load() // this line is needed when you're reading environtment variables from .env file.
// 	// This applies when you don't want to run docker compose up. Since docker is not running application can't read environment variables from docker-compose.yml
// 	// So you need this line to read those variables from .env so that you can run the application with the command
// 	// go run ./cmd/api
// 	// But remember docker variables always takes precedent over .env file variables. Application will not overwrite
// 	// Docker environment variables with environment variables from .env file
// 	// When you will be running docker compose up, you don't need the above line but keeping it there even when
// 	// you're running docker compose up will not mess up anything as the above code would definitely read environment variables
// 	// from .env file but later those(matching environment variables) would be overwritten by docker variables as docker variables
// 	// takes precedent. And it's best practise to keep the above line for .env file.
// 	// godotenv.Load() returns an error if it does not find the .env file in the root of the project and we're throwing out
// 	// this error here.

// 	dsn := os.Getenv("DSN")
// 	if dsn == "" {
// 		return nil, fmt.Errorf("DSN environment variable is required")
// 	}

// 	return &Config{
// 		Env:      getEnv("ENV", "production"),
// 		LogLevel: getEnv("LOG_LEVEL", "info"),
// 		Server: ServerConfig{
// 			Port:         getEnv("PORT", "80"),
// 			ReadTimeout:  getEnvDuration("SERVER_READ_TIMEOUT", 10*time.Second),
// 			WriteTimeout: getEnvDuration("SERVER_WRITE_TIMEOUT", 15*time.Second),
// 			IdleTimeout:  getEnvDuration("SERVER_IDLE_TIMEOUT", 60*time.Second),
// 		},
// 		Database: DatabaseConfig{
// 			DSN:             dsn,
// 			MaxConns:        int32(getEnvInt("DB_MAX_CONNS", 25)),
// 			MinConns:        int32(getEnvInt("DB_MIN_CONNS", 5)),
// 			MaxConnLifetime: getEnvDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
// 			MaxConnIdleTime: getEnvDuration("DB_MAX_CONN_IDLE_TIME", 5*time.Minute),
// 		},
// 		CORS: CORSConfig{
// 			AllowedOrigins: getEnvSlice("ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
// 		},
// 	}, nil
// }

// func getEnv(key, fallback string) string {
// 	if val := os.Getenv(key); val != "" {
// 		return val
// 	}
// 	return fallback
// }

// func getEnvInt(key string, fallback int) int {
// 	val := os.Getenv(key)
// 	if val == "" {
// 		return fallback
// 	}
// 	parsed, err := strconv.Atoi(val)
// 	if err != nil {
// 		return fallback
// 	}
// 	return parsed
// }

// func getEnvDuration(key string, fallback time.Duration) time.Duration {
// 	val := os.Getenv(key)
// 	if val == "" {
// 		return fallback
// 	}
// 	parsed, err := time.ParseDuration(val)
// 	if err != nil {
// 		return fallback
// 	}
// 	return parsed
// }

// func getEnvSlice(key string, fallback []string) []string {
// 	val := os.Getenv(key)
// 	if val == "" {
// 		return fallback
// 	}
// 	parts := strings.Split(val, ",")
// 	result := make([]string, 0, len(parts))
// 	for _, p := range parts {
// 		if trimmed := strings.TrimSpace(p); trimmed != "" {
// 			result = append(result, trimmed)
// 		}
// 	}
// 	if len(result) == 0 {
// 		return fallback
// 	}
// 	return result
// }

// New config codes after implementation of JWT Token

type Config struct {
	Env      string
	LogLevel string
	Server   ServerConfig
	Database DatabaseConfig
	CORS     CORSConfig
	JWT      JWTConfig
}

type ServerConfig struct {
	Port         string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
}

type DatabaseConfig struct {
	DSN             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

type CORSConfig struct {
	AllowedOrigins []string
}

type JWTConfig struct {
	Secret string
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	dsn := os.Getenv("DSN")
	if dsn == "" {
		return nil, fmt.Errorf("DSN environment variable is required")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if len(jwtSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET environment variable is required and must be at least 32 characters")
	}

	return &Config{
		Env:      getEnv("ENV", "production"),
		LogLevel: getEnv("LOG_LEVEL", "info"),
		Server: ServerConfig{
			Port:         getEnv("PORT", "80"),
			ReadTimeout:  getEnvDuration("SERVER_READ_TIMEOUT", 10*time.Second),
			WriteTimeout: getEnvDuration("SERVER_WRITE_TIMEOUT", 15*time.Second),
			IdleTimeout:  getEnvDuration("SERVER_IDLE_TIMEOUT", 60*time.Second),
		},
		Database: DatabaseConfig{
			DSN:             dsn,
			MaxConns:        int32(getEnvInt("DB_MAX_CONNS", 25)),
			MinConns:        int32(getEnvInt("DB_MIN_CONNS", 5)),
			MaxConnLifetime: getEnvDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute),
			MaxConnIdleTime: getEnvDuration("DB_MAX_CONN_IDLE_TIME", 5*time.Minute),
		},
		CORS: CORSConfig{
			AllowedOrigins: getEnvSlice("ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
		},
		JWT: JWTConfig{
			Secret: jwtSecret,
		},
	}, nil
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(val)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvSlice(key string, fallback []string) []string {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	parts := strings.Split(val, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	if len(result) == 0 {
		return fallback
	}
	return result
}

// Note:
// New improvement done on previous code:
// Adds JWT JWTConfig with fail-fast validation (len(jwtSecret) < 32), matching auth.NewTokenManager
