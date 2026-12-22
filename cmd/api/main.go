package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"restapiwithpaginationv2/internal/auth"
	"restapiwithpaginationv2/internal/config"
	"restapiwithpaginationv2/internal/database"
	"restapiwithpaginationv2/internal/handlers"
	"restapiwithpaginationv2/internal/logger"
	"restapiwithpaginationv2/internal/models"
	"restapiwithpaginationv2/internal/repository"

	"github.com/rs/zerolog/log"
)

// func main() {
// 	zerolog.TimeFieldFormat = time.RFC3339

// 	cfg, err := config.Load()
// 	if err != nil {
// 		log.Fatal().Err(err).Msg("configuration error")
// 	}

// 	dbPool, err := database.NewPostgresPool(cfg.DSN)
// 	if err != nil {
// 		log.Fatal().Err(err).Msg("database connection error")
// 	}
// 	defer dbPool.Close()

// 	userRepo := models.NewUserRepository(dbPool)
// 	userHandler := handlers.NewUserHandler(userRepo)
// 	healthHandler := handlers.NewHealthHandler(dbPool)

// 	srv := &http.Server{
// 		Addr:         ":" + cfg.Port,
// 		Handler:      NewRouter(cfg, healthHandler, userHandler),
// 		ReadTimeout:  10 * time.Second,
// 		WriteTimeout: 15 * time.Second,
// 		IdleTimeout:  60 * time.Second,
// 	}

// 	go func() {
// 		log.Info().Str("port", cfg.Port).Msg("starting HTTP server")
// 		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
// 			log.Fatal().Err(err).Msg("server failed")
// 		}
// 	}()

// 	quit := make(chan os.Signal, 1)
// 	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
// 	<-quit

// 	log.Info().Msg("shutting down server...")
// 	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
// 	defer cancel()

// 	if err := srv.Shutdown(ctx); err != nil {
// 		log.Error().Err(err).Msg("forced shutdown")
// 	}
// }

// Refactoring due to introduction of new config module
// Wire config.Load() into cmd/api/main.go

// func main() {
// 	cfg, err := config.Load()
// 	if err != nil {
// 		// Fallback logger in case config fails before logger.Init
// 		logger.Init("production", "info")
// 		log.Fatal().Err(err).Msg("configuration error")
// 	}

// 	logger.Init(cfg.Env, cfg.LogLevel)

// 	dbPool, err := database.NewPostgresPool(cfg.Database)
// 	if err != nil {
// 		log.Fatal().Err(err).Msg("database connection error")
// 	}
// 	defer dbPool.Close()

// 	userRepo := models.NewUserRepository(dbPool)
// 	userHandler := handlers.NewUserHandler(userRepo)
// 	healthHandler := handlers.NewHealthHandler(dbPool)

// 	srv := &http.Server{
// 		Addr:         ":" + cfg.Server.Port,
// 		Handler:      NewRouter(cfg.CORS, healthHandler, userHandler),
// 		ReadTimeout:  cfg.Server.ReadTimeout,
// 		WriteTimeout: cfg.Server.WriteTimeout,
// 		IdleTimeout:  cfg.Server.IdleTimeout,
// 	}

// 	go func() {
// 		log.Info().Str("env", cfg.Env).Str("port", cfg.Server.Port).Msg("starting HTTP server")
// 		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
// 			log.Fatal().Err(err).Msg("server failed")
// 		}
// 	}()

// 	quit := make(chan os.Signal, 1)
// 	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
// 	<-quit

// 	log.Info().Msg("shutting down server...")
// 	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
// 	defer cancel()

// 	if err := srv.Shutdown(ctx); err != nil {
// 		log.Error().Err(err).Msg("forced shutdown")
// 	}
// }

// New codes after introducing JWT Token and RBAC

func main() {
	cfg, err := config.Load()
	if err != nil {
		logger.Init("production", "info")
		log.Fatal().Err(err).Msg("configuration error")
	}

	logger.Init(cfg.Env, cfg.LogLevel)

	tokenManager, err := auth.NewTokenManager(cfg.JWT.Secret) // Adjust to cfg.JWTSecret if flat in config.Config
	if err != nil {
		log.Fatal().Err(err).Msg("jwt configuration error")
	}

	dbPool, err := database.NewPostgresPool(cfg.Database)
	if err != nil {
		log.Fatal().Err(err).Msg("database connection error")
	}
	defer dbPool.Close()

	// Repositories
	userRepo := models.NewUserRepository(dbPool)
	authRepo := repository.NewAuthRepository(dbPool)

	// Handlers
	healthHandler := handlers.NewHealthHandler(dbPool)
	authHandler := handlers.NewAuthHandler(authRepo, tokenManager)
	userHandler := handlers.NewUserHandler(userRepo)

	srv := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      NewRouter(cfg.CORS, tokenManager, healthHandler, authHandler, userHandler),
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}

	go func() {
		log.Info().Str("env", cfg.Env).Str("port", cfg.Server.Port).Msg("starting HTTP server")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Error().Err(err).Msg("forced shutdown")
	}
}
