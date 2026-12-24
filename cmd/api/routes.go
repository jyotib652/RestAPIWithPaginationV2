package main

import (
	"net/http"
	"time"

	"restapiwithpaginationv2/internal/auth"
	"restapiwithpaginationv2/internal/config"
	"restapiwithpaginationv2/internal/handlers"
	customMiddleware "restapiwithpaginationv2/internal/middleware"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// func NewRouter(
// 	cfg *config.Config,
// 	healthHandler *handlers.HealthHandler,
// 	userHandler *handlers.UserHandler,
// ) http.Handler {
// 	r := chi.NewRouter()

// 	r.Use(middleware.RequestID)
// 	r.Use(middleware.RealIP)
// 	r.Use(customMiddleware.RequestLogger)
// 	r.Use(middleware.Recoverer)
// 	r.Use(middleware.Timeout(15 * time.Second))
// 	r.Use(cors.Handler(cors.Options{
// 		AllowedOrigins:   cfg.AllowedOrigins,
// 		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
// 		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
// 		AllowCredentials: true,
// 		MaxAge:           300,
// 	}))

// 	r.Get("/healthz", healthHandler.Check)

// 	r.Route("/api/v1/users", func(r chi.Router) {
// 		r.Get("/", userHandler.List)
// 		r.Post("/", userHandler.Create)
// 		r.Get("/{id}", userHandler.Get)
// 		r.Delete("/{id}", userHandler.Delete)
// 	})

// 	return r
// }

// Refactoring due to introduction of new config module

// Wire config.CORSConfig into cmd/api/routes.go:

// Pass cfg.CORS into NewRouter
// func NewRouter(
// 	corsCfg config.CORSConfig,
// 	healthHandler *handlers.HealthHandler,
// 	userHandler *handlers.UserHandler,
// ) http.Handler {
// 	r := chi.NewRouter()

// 	r.Use(middleware.RequestID)
// 	r.Use(middleware.RealIP)
// 	r.Use(customMiddleware.RequestLogger)
// 	r.Use(middleware.Recoverer)
// 	r.Use(middleware.Timeout(15 * time.Second))
// 	r.Use(cors.Handler(cors.Options{
// 		AllowedOrigins:   corsCfg.AllowedOrigins,
// 		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
// 		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
// 		AllowCredentials: true,
// 		MaxAge:           300,
// 	}))

// 	r.Get("/healthz", healthHandler.Check)

// 	r.Route("/api/v1/users", func(r chi.Router) {
// 		r.Get("/", userHandler.List)
// 		r.Post("/", userHandler.Create)
// 		r.Get("/{id}", userHandler.Get)
// 		r.Delete("/{id}", userHandler.Delete)
// 	})

// 	return r
// }

// func NewRouter(
// 	corsCfg config.CORSConfig,
// 	tokenManager *auth.TokenManager,
// 	healthHandler *handlers.HealthHandler,
// 	authHandler *handlers.AuthHandler,
// 	userHandler *handlers.UserHandler,
// ) http.Handler {
// 	r := chi.NewRouter()

// 	r.Use(middleware.RequestID)
// 	r.Use(middleware.RealIP)
// 	r.Use(customMiddleware.RequestLogger)
// 	r.Use(middleware.Recoverer)
// 	r.Use(middleware.Timeout(15 * time.Second))
// 	r.Use(cors.Handler(cors.Options{
// 		AllowedOrigins:   corsCfg.AllowedOrigins,
// 		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
// 		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
// 		AllowCredentials: true,
// 		MaxAge:           300,
// 	}))

// 	// Public routes
// 	r.Get("/healthz", healthHandler.Check)

// 	r.Route("/api/v1/auth", func(r chi.Router) {
// 		r.Post("/login", authHandler.Login)
// 		r.Post("/refresh", authHandler.Refresh)
// 		r.Post("/logout", authHandler.Logout)
// 	})

// 	// Protected cursor-paginated user routes
// 	r.Group(func(r chi.Router) {
// 		r.Use(auth.Authenticate(tokenManager))

// 		r.Route("/api/v1/users", func(r chi.Router) {
// 			r.Get("/", userHandler.List)
// 			r.Post("/", userHandler.Create)
// 			r.Get("/{id}", userHandler.Get)
// 			r.Delete("/{id}", userHandler.Delete)
// 		})
// 	})

// 	return r
// }

func NewRouter(
	corsCfg config.CORSConfig,
	tokenManager auth.TokenVerifier,
	healthHandler *handlers.HealthHandler,
	authHandler *handlers.AuthHandler,
	userHandler *handlers.UserHandler,
) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(customMiddleware.RequestLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(15 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   corsCfg.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Public routes
	r.Get("/healthz", healthHandler.Check)

	r.Route("/api/v1/auth", func(r chi.Router) {
		r.Post("/login", authHandler.Login)
		r.Post("/refresh", authHandler.Refresh)
		r.Post("/logout", authHandler.Logout)
	})

	// Protected cursor-paginated user routes
	r.Group(func(r chi.Router) {
		r.Use(auth.Authenticate(tokenManager))

		r.Route("/api/v1/users", func(r chi.Router) {
			// Read access for all authenticated roles
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole(auth.RoleAdmin, auth.RoleViewer, auth.RoleUser))
				r.Get("/", userHandler.List)
				r.Get("/{id}", userHandler.Get)
			})

			// Write/delete access restricted to admins only
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole(auth.RoleAdmin))
				r.Post("/", userHandler.Create)
				r.Delete("/{id}", userHandler.Delete)
			})
		})
	})

	return r
}
