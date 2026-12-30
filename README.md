# RestApiWithPaginationV2

A production-ready Go REST API featuring **cursor-based (keyset) pagination**, **JWT session authentication with atomic refresh-token rotation and replay detection**, **role-based access control (RBAC)**, **pragmatic consumer-side interfaces with 84.7%+ test coverage**, **dual-mode Okta OIDC enterprise SSO**, and a **zero-dependency background `refresh_tokens` cleanup worker (`TokenCleaner`)**.

Built with **Go (`net/http` + `chi/v5`)**, **PostgreSQL (`pgx/v5`)**, **`zerolog`**, and **Docker Compose**.

---

## Table of Contents

1. [Architecture & Tech Stack Decisions](#1-architecture--tech-stack-decisions)
2. [Project Directory Layout](#2-project-directory-layout)
3. [Getting Started (Local & Docker Compose)](#3-getting-started-local--docker-compose)
4. [API Endpoints & Access Matrix](#4-api-endpoints--access-matrix)
5. [Database Schema & Indexing](#5-database-schema--indexing)
6. [Deep Dive: Cursor-Based Pagination & Query Optimizations](#6-deep-dive-cursor-based-pagination--query-optimizations)
7. [Deep Dive: JWT Authentication, Token Rotation, RBAC & Background Token Cleanup](#7-deep-dive-jwt-authentication-token-rotation-rbac--background-token-cleanup)
8. [Deep Dive: Pragmatic Interfaces & Testing Strategy](#8-deep-dive-pragmatic-interfaces--testing-strategy)
9. [End-to-End Request Lifecycle](#9-end-to-end-request-lifecycle)
10. [Deep Dive: Okta OIDC Enterprise SSO Architecture & Implementation Plan](#10-deep-dive-okta-oidc-enterprise-sso-architecture--implementation-plan)
11. [Step-by-Step Okta Admin Console Setup & End-to-End Testing Guide](#11-step-by-step-okta-admin-console-setup--end-to-end-testing-guide)

---

## 1. Architecture & Tech Stack Decisions

| Layer / Feature | Choice / Package | Rationale |
| :--- | :--- | :--- |
| **HTTP Router & Middleware** | `go-chi/chi/v5` + `go-chi/cors` | Uses standard `net/http` (`func(http.Handler) http.Handler`), keeping authentication (`Authenticate`) and authorization (`RequireRole`) cleanly decoupled from `UserHandler` and database repositories. |
| **Database & Driver** | PostgreSQL (`pgx/v5/pgxpool`) | High-performance connection pooling with row-level locking (`SELECT ... FOR UPDATE OF rt`) for atomic refresh-token rotation. |
| **Cursor Pagination** | Keyset Pagination on `(created_at DESC, id DESC)` | Avoids `OFFSET` performance degradation on large tables by encoding `created_at|id` into a URL-safe Base64 cursor and fetching `limit + 1` rows. |
| **JWT & Sessions** | `golang-jwt/jwt/v5` + **15m Access Token + 7d Refresh Token** | Pure stateless JWTs cannot be revoked immediately if `user_active` becomes `false`. Short-lived HS256 Access JWTs keep read routes fast in memory, while SHA-256 hashed Refresh Tokens in PostgreSQL survive container restarts and allow instant session revocation. |
| **Token Rotation & Replay Defense** | `family_id` (`google/uuid`) + `FOR UPDATE OF rt` | Every login starts a `family_id`. Rotating a token revokes the old one and issues a replacement in the same family; replaying an already-revoked token revokes the **entire `family_id`**, kicking out both attacker and victim. |
| **Background Token Cleanup** | `TokenCleaner` (`time.NewTicker` + `sync.WaitGroup`) | Periodically purges expired tokens (`expires_at <= NOW()`) and revoked tokens older than 7 days—preventing unbounded `refresh_tokens` table/index bloat with zero external job schedulers (no Temporal, Redis, or OS cron needed). |
| **Password Hashing** | `golang.org/x/crypto/bcrypt` | Industry-standard adaptive password hashing (`DefaultCost`). |
| **RBAC** | `users.role` (`CHECK` constraint) + `RoleAdmin`/`RoleViewer`/`RoleUser` constants + `RequireRole(...)` | Embedding `role` (`admin`, `viewer`, `user`) in the signed Access JWT avoids extra database lookups on every paginated request, while `createUserRequest.validate()` and SQL `CHECK` constraints enforce valid role values. |
| **Interfaces & Testing** | Consumer-side interfaces (`UserStore`, `AuthStore`, `TokenVerifier`, `UserSyncer`) + Real PostgreSQL (`TEST_DSN`) | Avoids Java/C#-style producer interfaces and driver mocks ("mock soup"). Repositories stay concrete and run integration tests against real PostgreSQL, while handlers and auth middleware use minimal consumer interfaces with lightweight function-field fakes. |
| **Logging & Config** | `rs/zerolog` + `joho/godotenv` | Global structured JSON logging (`logger.Init`) with `ConsoleWriter` in `development`; `.env` loaded locally while Docker Compose environment variables take precedence. |
| **Enterprise SSO (Dual-Mode)** | `coreos/go-oidc/v3` + `CompositeVerifier` | Verifies Okta RS256 Access Tokens locally via cached JWKS public keys while preserving seamless fallback to local HS256 JWTs during Okta outages or local development. |

---

## 2. Project Directory Layout

```text
RestApiWithPaginationV2/
├── cmd/api/
│   ├── main.go                       # Loads config, initializes logger, DB pool, TokenManager/Okta verifier, TokenCleaner, repos & handlers
│   └── routes.go                     # Configures top-level CORS/logging middlewares & role-protected Chi route groups
├── internal/
│   ├── auth/
│   │   ├── jwt.go                    # TokenManager, AuthClaims (Email, Role, Subject), RoleAdmin/RoleViewer/RoleUser constants
│   │   ├── jwt_test.go               # Unit tests for TokenManager, JWT signing/parsing, refresh tokens & bcrypt
│   │   ├── middleware.go             # TokenVerifier interface, Authenticate() & RequireRole() middlewares + ClaimsFromContext()
│   │   ├── middleware_test.go        # Table-driven unit tests for Authenticate(), RequireRole() & custom TokenVerifier fakes
│   │   ├── okta.go                   # Okta RS256 Access Token verifier, CompositeVerifier (dual-mode) & group-to-role mapping
│   │   └── okta_test.go              # Unit tests for Okta JWKS verification, group mapping & local JWT fallback
│   ├── config/
│   │   ├── config.go                 # Loads ENV, LOG_LEVEL, Server, Database, CORS, JWT_SECRET (>= 32 chars) & Okta settings
│   │   └── config_test.go            # Unit tests for env loading, defaults, fallbacks, validation & .env file parsing
│   ├── database/
│   │   └── postgres.go               # pgxpool connection setup (thin driver config; verified via runtime & integration tests)
│   ├── handlers/
│   │   ├── auth_handler.go           # AuthStore interface + POST /login, /refresh, /logout with zerolog security audit logs
│   │   ├── auth_handler_test.go      # Unit tests for AuthHandler using lightweight fakeAuthStore function fields
│   │   ├── health_handler.go         # GET /healthz
│   │   ├── user_handler.go           # UserStore interface + cursor-paginated List, role-validated Create, Get, Delete endpoints
│   │   └── user_handler_test.go      # Unit tests for UserHandler using lightweight fakeUserStore function fields
│   ├── logger/
│   │   ├── logger.go                 # Configures global zerolog.Logger with timestamp & service tag
│   │   └── logger_test.go            # Unit tests for development ConsoleWriter, production JSON & fallback log levels
│   ├── middleware/
│   │   ├── logger.go                 # Custom HTTP RequestLogger middleware
│   │   └── logger_test.go            # Unit tests verifying structured request_id, status & duration_ms logging
│   ├── models/
│   │   ├── user.go                   # User struct (with Role), EncodeCursor/DecodeCursor, concrete UserRepository (incl. JIT Upsert)
│   │   └── user_test.go              # Cursor unit tests + PostgreSQL integration tests (guarded by TEST_DSN)
│   └── repository/
│       ├── auth_repository.go        # Concrete AuthRepository: GetUserByEmail, Store/Rotate/RevokeRefreshToken, DeleteExpiredOrRevokedTokens
│       ├── token_cleaner.go          # Lightweight background ticker worker with graceful shutdown for purging dead refresh tokens
│       └── auth_repository_test.go   # PostgreSQL integration tests for token rotation, replay detection & background cleanup (guarded by TEST_DSN)
├── DatabaseQuery.sql                 # PostgreSQL schema (users with role CHECK constraint, refresh_tokens, indexes) & seed users
├── Dockerfile
├── Makefile                          # Automation targets (up, up_build, down, test_db_init, docker_test_db_init, test_unit, test)
├── .env                              # Local environment variables (DSN, JWT_SECRET, ALLOWED_ORIGINS, OKTA_*, etc.)
└── README.md                         # Project documentation & architectural reference
```

---

## 3. Getting Started (Local & Docker Compose)

### Prerequisites
* **Go 1.22+**
* **PostgreSQL 14+** (local installation or Docker & Docker Compose)

### Environment Variables (`.env`)
Generate a strong 64-character hex secret for JWT signing:
```bash
openssl rand -hex 32
```

Create a `.env` file in the project root:
```env
ENV=development
LOG_LEVEL=debug
PORT=8080
DSN=postgres://postgres:postgres@localhost:5432/users?sslmode=disable

DB_MAX_CONNS=25
DB_MIN_CONNS=5
DB_MAX_CONN_LIFETIME=30m
DB_MAX_CONN_IDLE_TIME=5m

ALLOWED_ORIGINS=http://localhost:3000
JWT_SECRET=a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321

# Optional Okta OIDC Enterprise SSO (Dual-Mode: leaves local HS256 JWT active when set or unset)
OKTA_ISSUER=
OKTA_AUDIENCE=api://default
OKTA_ADMIN_GROUP=app-admins
OKTA_VIEWER_GROUP=app-viewers
```

### Run Locally (Without Docker)
1. Apply `DatabaseQuery.sql` to your local `users` database:
   ```bash
   psql -U postgres -h localhost -d users -f DatabaseQuery.sql
   ```
2. Start the API server:
   ```bash
   go mod tidy
   go run ./cmd/api
   ```
The API is exposed on `http://localhost:8080`.

### Run with Docker Compose
```bash
make up_build
```
*(Or `docker compose up --build -d`.)* Apply `DatabaseQuery.sql` to initialize the `users` and `refresh_tokens` tables along with seeded role accounts (all using password `secret`):
* `admin@example.com` (`role: "admin"`)
* `admin2@example.com` (`role: "viewer"`)
* `testUser1@example.com` (`role: "user"`)

The API is exposed on `http://localhost:8081` under Docker Compose.

### Running Tests & Coverage (`Makefile` Targets)

Keep `TEST_DSN` pointing to an isolated `users_test` database—never your dev `users` database—because the integration tests execute `TRUNCATE TABLE refresh_tokens, users CASCADE` before each run.

| Makefile Target | Command Equivalent | Purpose |
| :--- | :--- | :--- |
| `make test_unit` | `go test -cover ./internal/...` | Runs fast unit tests across all packages without requiring PostgreSQL (`TEST_DSN` unset; integration tests skip cleanly). |
| `make test_db_init` | `PGPASSWORD=postgres psql -U postgres -h localhost -c "CREATE DATABASE users_test;"` + `-f DatabaseQuery.sql` | One-time setup creating `users_test` and loading `DatabaseQuery.sql` on a local PostgreSQL installation (`localhost:5432`). |
| `make docker_test_db_init` | `docker exec -i ... psql -U postgres -c "CREATE DATABASE users_test;"` + `< DatabaseQuery.sql` | One-time setup creating `users_test` and loading `DatabaseQuery.sql` inside the Docker `postgres:14.5` container. |
| `make test` | `TEST_DSN="postgres://postgres:postgres@localhost:5432/users_test?sslmode=disable" go test -coverprofile=coverage.out ./internal/...` | Runs the complete unit + PostgreSQL integration test suite, prints total statement coverage (`84.7%+`), and removes `coverage.out`. |

---

## 4. API Endpoints & Access Matrix

| Method | Endpoint | Access Level | Description |
| :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | Public | Health check verifying database connectivity |
| `POST` | `/api/v1/auth/login` | Public | Authenticates local user credentials; returns 15m Access JWT (with `role` claim) + 7d Refresh Token |
| `POST` | `/api/v1/auth/refresh` | Public | Atomically rotates refresh token and issues a new token pair |
| `POST` | `/api/v1/auth/logout` | Public | Revokes the entire session `family_id` tied to the submitted refresh token |
| `GET` | `/api/v1/users?cursor=&limit=` | Authenticated (`admin`, `viewer`, `user` — Local JWT or Okta SSO) | Cursor-paginated user list sorted by `created_at DESC, id DESC` |
| `GET` | `/api/v1/users/{id}` | Authenticated (`admin`, `viewer`, `user` — Local JWT or Okta SSO) | Fetches a single user by ID (includes `role` in response) |
| `POST` | `/api/v1/users` | Admin Only (`admin` — Local JWT or Okta SSO) | Creates a new user with bcrypt-hashed password and validated `role` (defaults to `user`) |
| `DELETE` | `/api/v1/users/{id}` | Admin Only (`admin` — Local JWT or Okta SSO) | Deletes a user by ID (cascades to `refresh_tokens`) |

---

## 5. Database Schema & Indexing

```sql
CREATE TABLE "users" (
    id VARCHAR(255) PRIMARY KEY NOT NULL DEFAULT (uuid_generate_v4()),
    email VARCHAR(50) UNIQUE NOT NULL,
    first_name VARCHAR(50) NOT NULL,
    last_name VARCHAR(50) NOT NULL,
    password VARCHAR(100) NOT NULL,
    role VARCHAR(20) NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'viewer', 'user')),
    user_active BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_users_pagination ON users (created_at DESC, id DESC);

CREATE TABLE "refresh_tokens" (
    id VARCHAR(255) PRIMARY KEY NOT NULL DEFAULT (uuid_generate_v4()),
    user_id VARCHAR(255) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id VARCHAR(255) NOT NULL,
    token_hash VARCHAR(64) UNIQUE NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens(user_id);
CREATE INDEX idx_refresh_tokens_family_id ON refresh_tokens(family_id);
```

---

## 6. Deep Dive: Cursor-Based Pagination & Query Optimizations

Implemented in `ListPaginated(ctx context.Context, cursor string, limit int) ([]User, string, error)` inside `internal/models/user.go`:
1. **Lookahead (`limit + 1` trick):** Fetches one extra row (`limit + 1`) to avoid expensive `SELECT COUNT(*)` queries.
2. **Deterministic Keyset Comparison:** Uses `WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT $3` so ties on `created_at` never skip or duplicate rows.
3. **Split First-Page and Next-Page Queries:** Avoids `OR $1 IS NULL` generic plan sequential scans and keeps `ts` and `id` on the stack instead of escaping to the heap.

---

## 7. Deep Dive: JWT Authentication, Token Rotation, RBAC & Background Token Cleanup

1. **Login (`POST /api/v1/auth/login`):** Generates a **15-minute HS256 Access JWT** (`AuthClaims` embedding `Email`, `Role`, and `Subject = userID`) and a **7-day 32-byte random Refresh Token** tied to a `family_id`.
2. **Atomic Refresh Rotation & Replay Detection (`POST /api/v1/auth/refresh`):** Locks only the token row (`FOR UPDATE OF rt`). Replaying an already-revoked token revokes the entire `family_id`, commits, and returns `ErrTokenReuseDetected`.
3. **RBAC Middleware (`auth.RequireRole`):** Pre-builds an `O(1)` lookup map of allowed roles at router setup time; rejects missing claims with `401 Unauthorized` and disallowed roles with `403 Forbidden`.
4. **Zero-Dependency Background `refresh_tokens` Cleanup Worker (`internal/repository/token_cleaner.go`):**
   * **Why Physical Deletion Is Needed Alongside Logical Revocation:** `RotateRefreshToken` marks old tokens `revoked = TRUE` and inserts a replacement row on every refresh, while `Logout` and replay detection also set `revoked = TRUE` without deleting rows. Without periodic physical deletion, `refresh_tokens` accumulates millions of dead rows over time, degrading PostgreSQL B-tree index write throughput and autovacuum overhead.
   * **How `TokenCleaner` Works:** A lightweight `time.NewTicker` goroutine (running hourly by default and coordinated via `context.Context` + `sync.WaitGroup` for clean `SIGINT`/`SIGTERM` shutdown) calls `AuthRepository.DeleteExpiredOrRevokedTokens`:
     * Immediately purges expired tokens (`expires_at <= NOW()`).
     * Retains recently revoked tokens for a 7-day retention window (`revoked = TRUE AND created_at < NOW() - INTERVAL '7 days'`) so replay-attack detection (`ErrTokenReuseDetected`) still catches stolen tokens replayed shortly after rotation before purging older revoked rows.
   * **Why Zero External Dependencies Beat Temporal / OS Cron Here:** Running `time.NewTicker` inside the existing Go process keeps the deployment footprint to **1 Go binary + 1 PostgreSQL database**—with no external Temporal server cluster, Redis broker, or container cron sidecars to maintain.

---

## 8. Deep Dive: Pragmatic Interfaces & Testing Strategy

1. **Consumer-Side Interfaces:** `handlers.UserStore`, `handlers.AuthStore`, `auth.TokenVerifier`, and `auth.UserSyncer` define only the methods each caller uses, while concrete repositories (`*models.UserRepository`, `*repository.AuthRepository`) satisfy them implicitly.
2. **Verified Statement Coverage (`84.7%+` Overall):**

| Package | Coverage | Test Type |
| :--- | :--- | :--- |
| `internal/config` | **100.0%** | Unit tests (`config_test.go`) |
| `internal/logger` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/middleware` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/auth` | **94.4%** | Unit tests (`jwt_test.go`, `middleware_test.go`, `okta_test.go`) |
| `internal/handlers` | **87.2%** | Unit tests with function-field fakes (`user_handler_test.go`, `auth_handler_test.go`) |
| `internal/models` | **85.4%** | Cursor unit tests + PostgreSQL integration tests (`user_test.go`) |
| `internal/repository` | **82.2%+** | PostgreSQL integration tests (`auth_repository_test.go`, `token_cleaner.go`) |
| `internal/database` | `0.0%` | Thin `pgxpool` driver configuration (verified via runtime & integration tests) |
| **Total (`./internal/...`)** | **84.7%+** | **Combined unit + integration statement coverage** |

---

## 9. End-to-End Request Lifecycle

```text
Incoming HTTP Request
  │
  ▼
[Global Chi Middlewares] RequestID -> RealIP -> RequestLogger -> Recoverer -> Timeout(15s) -> CORS
  │
  ├──► Public Routes (/healthz, /api/v1/auth/login, /refresh, /logout)
  │
  ▼
[auth.Authenticate(verifier TokenVerifier)]
  ├── Dual-Mode Verifier (CompositeVerifier):
  │     1. Validates Okta RS256 Access Token via cached JWKS (when OKTA_ISSUER is set) + optional JIT DB upsert
  │     2. Falls back to Local HS256 TokenManager when token is a local JWT or Okta is disabled
  └── Stores normalized AuthClaims{Email, Role, RegisteredClaims{Subject: UserID}} in r.Context()
  │
  ▼
[auth.RequireRole(...)] -> [UserHandler (UserStore) -> UserRepository]

[Background Worker: repository.TokenCleaner]
  └── Periodically deletes expired & >7d revoked refresh tokens via time.NewTicker (stops gracefully on SIGINT/SIGTERM)
```

---

## 10. Deep Dive: Okta OIDC Enterprise SSO Architecture & Implementation Plan

1. **Okta Access Tokens vs. ID Tokens:** Validates Okta Access Tokens (`aud = api://default` or `OKTA_AUDIENCE`) rather than ID Tokens (`aud = OKTA_CLIENT_ID`), preventing confused-deputy token replay across apps and allowing custom `groups` claims directly on the API bearer token.
2. **Dual-Mode Verifier (`CompositeVerifier`):** Validates Okta RS256 Access Tokens first when `OKTA_ISSUER` is configured, and falls back seamlessly to local HS256 `TokenManager` so local `/api/v1/auth/login` accounts remain usable during Okta outages or offline development.
3. **Just-In-Time (JIT) User Sync (`UpsertSSOUser`):** Upserts authenticated Okta users into PostgreSQL (`INSERT INTO users ... ON CONFLICT (email) DO UPDATE`), assigns `AuthClaims.Subject = dbUser.ID` so SSO users appear in `GET /api/v1/users`, stores a non-loginable password sentinel (`!okta-sso-managed!`), and blocks deactivated accounts (`ErrSSOUserInactive`).

---

## 11. Step-by-Step Okta Admin Console Setup & End-to-End Testing Guide

Use this reference guide whenever you sign up for an **Okta Integrator Free Plan** (requires a work, school, or custom-domain email—consumer webmail domains like `@gmail.com` or `@zohomail.in` are blocked by Okta's sign-up form).

> **Tip:** Even without an external Okta tenant or business email, `internal/auth/okta_test.go` spins up a local `httptest.Server` serving a full OIDC discovery document and RSA-2048 JWKS keys—so every line of your Okta signature verification, audience validation, group mapping, and JIT user sync logic is already verified locally via `make test`.

1. **Create Groups (`Directory > Groups`):** Add `app-admins` and `app-viewers` and assign your test user.
2. **Configure Claims (`Security > API > default > Claims`):** Add `groups` (Access Token, Value type `Groups`, Regex `.*`) and `email` (Access Token, Value type `Expression`, `user.email`).
3. **Register App (`Applications > Create App Integration`):** Choose **OIDC -> Single-Page Application (SPA)** with **Authorization Code** grant and redirect URI `http://localhost:3000/login/callback`.
4. **Mint Token (`Security > API > default > Token Preview`):** Select your app, grant type `Authorization Code`, user, and scopes `openid profile email`, then copy the **Access Token**.
5. **Test Against Go API:** Set `OKTA_ISSUER=https://<your-okta-domain>.okta.com/oauth2/default` in `.env`, start the server, and send `Authorization: Bearer <OKTA_ACCESS_TOKEN>` to `GET /api/v1/users` and `POST /api/v1/users`.
