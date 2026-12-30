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
// ###########################################################################################################################

// New codes after introducing JWT Token and RBAC

// func main() {
// 	cfg, err := config.Load()
// 	if err != nil {
// 		logger.Init("production", "info")
// 		log.Fatal().Err(err).Msg("configuration error")
// 	}

// 	logger.Init(cfg.Env, cfg.LogLevel)

// 	tokenManager, err := auth.NewTokenManager(cfg.JWT.Secret) // Adjust to cfg.JWTSecret if flat in config.Config
// 	if err != nil {
// 		log.Fatal().Err(err).Msg("jwt configuration error")
// 	}

// 	dbPool, err := database.NewPostgresPool(cfg.Database)
// 	if err != nil {
// 		log.Fatal().Err(err).Msg("database connection error")
// 	}
// 	defer dbPool.Close()

// 	// Repositories
// 	userRepo := models.NewUserRepository(dbPool)
// 	authRepo := repository.NewAuthRepository(dbPool)

// 	// Handlers
// 	healthHandler := handlers.NewHealthHandler(dbPool)
// 	authHandler := handlers.NewAuthHandler(authRepo, tokenManager)
// 	userHandler := handlers.NewUserHandler(userRepo)

// 	srv := &http.Server{
// 		Addr:         ":" + cfg.Server.Port,
// 		Handler:      NewRouter(cfg.CORS, tokenManager, healthHandler, authHandler, userHandler),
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

// #####################################################################################################################################
// New codes after introducing Okta/OIDc authorization

// Notice how main.go handles Okta initialization gracefully:
// • If OKTA_ISSUER is empty, it runs purely with local HS256 JWTs.
// • If OKTA_ISSUER is set but Okta is temporarily unreachable at startup, it logs a warning and still starts up using TokenManager so your API remains available.

func main() {
	cfg, err := config.Load()
	if err != nil {
		logger.Init("production", "info")
		log.Fatal().Err(err).Msg("configuration error")
	}

	logger.Init(cfg.Env, cfg.LogLevel)

	tokenManager, err := auth.NewTokenManager(cfg.JWT.Secret)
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

	// Dual-Mode TokenVerifier: Okta RS256 Access Tokens + Local HS256 JWT fallback
	var oktaVerifier auth.TokenVerifier
	if cfg.Okta.Issuer != "" {
		oidcCtx, oidcCancel := context.WithTimeout(context.Background(), 10*time.Second)
		ov, err := auth.NewOktaVerifier(oidcCtx, cfg.Okta, userRepo)
		oidcCancel()
		if err != nil {
			log.Warn().
				Err(err).
				Str("okta_issuer", cfg.Okta.Issuer).
				Msg("okta oidc initialization failed; continuing with local JWT authentication only")
		} else {
			oktaVerifier = ov
			log.Info().
				Str("okta_issuer", cfg.Okta.Issuer).
				Str("okta_audience", cfg.Okta.Audience).
				Msg("okta oidc enterprise SSO enabled (dual-mode with local JWT fallback)")
		}
	}

	verifier := auth.NewCompositeVerifier(oktaVerifier, tokenManager)

	// Handlers
	healthHandler := handlers.NewHealthHandler(dbPool)
	authHandler := handlers.NewAuthHandler(authRepo, tokenManager)
	userHandler := handlers.NewUserHandler(userRepo)

	// Start lightweight background refresh_tokens cleanup worker (zero external dependencies)
	cleanerCtx, cancelCleaner := context.WithCancel(context.Background())
	tokenCleaner := repository.NewTokenCleaner(
		authRepo,
		repository.DefaultCleanupInterval,
		repository.DefaultRevokedRetention,
	)
	tokenCleaner.Start(cleanerCtx)

	srv := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      NewRouter(cfg.CORS, verifier, healthHandler, authHandler, userHandler),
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
	cancelCleaner()
	tokenCleaner.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Error().Err(err).Msg("forced shutdown")
	}
}
