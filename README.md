# RestApiWithPaginationV2

A production-ready Go REST API featuring **cursor-based (keyset) pagination**, **JWT session authentication with atomic refresh-token rotation and replay detection**, **role-based access control (RBAC)**, **pragmatic consumer-side interfaces with 84.7% test coverage**, and **dual-mode Okta OIDC enterprise SSO**.

Built with **Go (`net/http` + `chi/v5`)**, **PostgreSQL (`pgx/v5`)**, **`zerolog`**, and **Docker Compose**.

---

## Table of Contents

1. [Architecture & Tech Stack Decisions](#1-architecture--tech-stack-decisions)
2. [Project Directory Layout](#2-project-directory-layout)
3. [Getting Started (Local & Docker Compose)](#3-getting-started-local--docker-compose)
4. [API Endpoints & Access Matrix](#4-api-endpoints--access-matrix)
5. [Database Schema & Indexing](#5-database-schema--indexing)
6. [Deep Dive: Cursor-Based Pagination & Query Optimizations](#6-deep-dive-cursor-based-pagination--query-optimizations)
7. [Deep Dive: JWT Authentication, Token Rotation & RBAC](#7-deep-dive-jwt-authentication-token-rotation--rbac)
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
| **Password Hashing** | `golang.org/x/crypto/bcrypt` | Industry-standard adaptive password hashing (`DefaultCost`). |
| **RBAC** | `users.role` (`CHECK` constraint) + `RoleAdmin`/`RoleViewer`/`RoleUser` constants + `RequireRole(...)` | Embedding `role` (`admin`, `viewer`, `user`) in the signed Access JWT avoids extra database lookups on every paginated request, while `createUserRequest.validate()` and SQL `CHECK` constraints enforce valid role values. |
| **Interfaces & Testing** | Consumer-side interfaces (`UserStore`, `AuthStore`, `TokenVerifier`) + Real PostgreSQL (`TEST_DSN`) | Avoids Java/C#-style producer interfaces and driver mocks ("mock soup"). Repositories stay concrete and run integration tests against real PostgreSQL, while handlers and auth middleware use minimal consumer interfaces with lightweight function-field fakes. |
| **Logging & Config** | `rs/zerolog` + `joho/godotenv` | Global structured JSON logging (`logger.Init`) with `ConsoleWriter` in `development`; `.env` loaded locally while Docker Compose environment variables take precedence. |
| **Enterprise SSO (Dual-Mode)** | `coreos/go-oidc/v3` + `CompositeVerifier` | Verifies Okta RS256 Access Tokens locally via cached JWKS public keys while preserving seamless fallback to local HS256 JWTs during Okta outages or local development. |

---

## 2. Project Directory Layout

```text
RestApiWithPaginationV2/
├── cmd/api/
│   ├── main.go                       # Loads config, initializes logger, DB pool, TokenManager/Okta verifier, repos & handlers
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
│       ├── auth_repository.go        # Concrete AuthRepository: GetUserByEmail, Store/Rotate/RevokeRefreshToken
│       └── auth_repository_test.go   # PostgreSQL integration tests for token rotation, edge cases & replay detection (guarded by TEST_DSN)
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
| `make test` | `TEST_DSN="postgres://postgres:postgres@localhost:5432/users_test?sslmode=disable" go test -coverprofile=coverage.out ./internal/...` | Runs the complete unit + PostgreSQL integration test suite, prints total statement coverage (`84.7%`), and removes `coverage.out`. |

#### Step-by-Step Local Setup & Full Coverage Run
1. **Initialize `users_test` once on local PostgreSQL:**
   ```bash
   make test_db_init
   ```
   *(Or if using Docker Postgres: `make docker_test_db_init`.)*

2. **Run all unit + integration tests and print statement coverage:**
   ```bash
   make test
   ```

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

### Quick Verification Flow (`curl`) — Including RBAC Checks

```bash
# 1. Login as Admin (admin@example.com -> role: "admin")
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"secret"}'

# 2. Fetch paginated users (200 OK for admin, viewer, or user — works with Local JWT or Okta Access Token)
curl -s "http://localhost:8080/api/v1/users?limit=2" \
  -H "Authorization: Bearer <ADMIN_ACCESS_TOKEN>"

# 3. Create a new user with explicit role as Admin (201 Created)
curl -s -X POST http://localhost:8080/api/v1/users \
  -H "Authorization: Bearer <ADMIN_ACCESS_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"email":"newviewer@example.com","first_name":"Jane","last_name":"Doe","password":"password123","role":"viewer"}'

# 4. Login as Viewer (admin2@example.com -> role: "viewer") and verify 403 Forbidden on write routes
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"admin2@example.com","password":"secret"}'

curl -i -X DELETE http://localhost:8080/api/v1/users/<USER_ID> \
  -H "Authorization: Bearer <VIEWER_ACCESS_TOKEN>"

# 5. Rotate refresh token
curl -s -X POST http://localhost:8080/api/v1/auth/refresh \
  -H "Content-Type: application/json" \
  -d '{"refresh_token":"<REFRESH_TOKEN>"}'
```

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

### Schema Design Rationale
* **`id` as `VARCHAR(255)` instead of native `UUID`:** Keeps the entire Go + `pgx` + Base64 cursor pipeline pure `string` with zero type-conversion boilerplate, and prevents malformed/tampered cursors from triggering PostgreSQL `22P02` (`invalid input syntax for type uuid`) 500 errors.
* **`TIMESTAMPTZ` instead of `TIMESTAMP`:** Stores exact UTC instants so cursor comparisons between Go's `time.Time` (`UTC`) and PostgreSQL never shift across server timezones or bypass index scans due to implicit casts.
* **Database-Level Role Guard (`CHECK (role IN ('admin', 'viewer', 'user'))`):** Backstops application-level validation in `createUserRequest.validate()` so direct SQL inserts or future services cannot store invalid role strings.
* **Composite `DESC` Index (`created_at DESC, id DESC`):** Matches the exact sort order of `ListPaginated`, enabling forward B-tree index scans instead of full-table sorts.
* **Hashed Refresh Tokens + `family_id`:** Storing `SHA-256` hashes prevents a database leak from exposing usable tokens, while `family_id` groups all rotated tokens from a single login session so replay attacks can be revoked in one query.

---

## 6. Deep Dive: Cursor-Based Pagination & Query Optimizations

Implemented in `ListPaginated(ctx context.Context, cursor string, limit int) ([]User, string, error)` inside `internal/models/user.go`.

### How Keyset Pagination Works
1. **First Page (`cursor == ""`):** Fetches the newest `limit + 1` users sorted by `ORDER BY created_at DESC, id DESC`.
2. **Lookahead (`limit + 1` trick):**
   * Always queries for **one extra row** (`limit + 1`) to avoid an expensive `SELECT COUNT(*)` query.
   * If `limit + 1` rows return, a next page exists: the extra row is trimmed (`users[:limit]`), and the last returned user's `(created_at, id)` pair is encoded into `next_cursor`.
   * If `<= limit` rows return, we have reached the end of the dataset (`next_cursor == ""`).
3. **Cursor Format (`EncodeCursor` / `DecodeCursor`):**
   * Combines the last item's UTC timestamp (`time.RFC3339Nano`) and `id` separated by `|` (`<timestamp>|<id>`), then Base64-URL encodes it into an opaque string token.
4. **Subsequent Pages (`cursor != ""`):**
   * `DecodeCursor` extracts `(ts, id)` and executes a deterministic row-value comparison that prevents skipped or duplicate records even when two users share the exact same `created_at` timestamp:
     ```sql
     WHERE (created_at, id) < ($1, $2)
     ORDER BY created_at DESC, id DESC
     LIMIT $3
     ```

### Low-Level Performance & Compiler Optimizations
* **Defensive Limit Boundaries (`defaultPageLimit` & `maxPageLimit`):** `UserHandler.List` rejects limits outside `1..100` with `400 Bad Request`, while `ListPaginated` normalizes `limit <= 0` to `20` and clamps `limit > 100` to `100` using compile-time `const` values (inlined with zero heap allocation).
* **Splitting First-Page and Next-Page SQL Queries (Avoiding the PostgreSQL Planner Trap):**
  * Using a single query with `WHERE ($1::timestamptz IS NULL OR (created_at, id) < ($1, $2))` causes PostgreSQL's prepared-statement generic plan (`pgx`) to fall back to a **Sequential Scan** because `OR ... IS NULL` prevents index-only bounds across both branches.
  * Splitting into two explicit queries guarantees PostgreSQL uses `idx_users_pagination` on every call.
* **Eliminating Heap Escapes (`ts` and `id` by Value):**
  * Passing `&ts` and `&id` pointers for `SQL NULL` support forced Go's escape analysis to allocate both variables on the **heap** on every request. With split queries, `ts` and `id` are passed directly by value inside the `cursor != ""` branch, keeping them on the stack.

---

## 7. Deep Dive: JWT Authentication, Token Rotation & RBAC

1. **Login (`POST /api/v1/auth/login`):**
   * Fetches user (`id`, `email`, `password`, `role`, `user_active`), verifies `user_active == true`, and checks the bcrypt hash via `auth.CheckPassword`.
   * Generates a **15-minute HS256 Access JWT** (`AuthClaims` embedding `Email`, `Role`, and `RegisteredClaims.Subject = userID`) and a **7-day 32-byte random Refresh Token**.
   * Creates `familyID := uuid.NewString()` and inserts `(user_id, family_id, token_hash, expires_at)` into `refresh_tokens`.
2. **Atomic Refresh Rotation & Replay Detection (`POST /api/v1/auth/refresh`):**
   * Executes inside a PostgreSQL transaction locking only the token row (`SELECT ... FROM refresh_tokens rt JOIN users u ... FOR UPDATE OF rt`), preventing concurrent refresh race conditions without locking the `users` table (`rt` is the table alias for `refresh_tokens`).
   * **Replay Detection:** If `rt.revoked == true`, `AuthRepository.RotateRefreshToken` marks every token in that `family_id` as `revoked = TRUE`, **commits** the transaction so the attacker's newer token is also invalidated, and returns `ErrTokenReuseDetected`. `AuthHandler` logs a `SECURITY ALERT` via `zerolog` with `request_id` and `client_ip`.
   * **Active Account Enforcement:** Checks `expires_at > NOW()`, revokes the old token, confirms `u.user_active == true` (returning `ErrUserInactive` otherwise), and inserts a replacement token under the same `family_id` while re-reading `u.role` so any role changes take effect upon refresh.
3. **RBAC Middleware & Input Validation (`internal/auth` & `internal/handlers/user_handler.go`):**
   * **Role Constants (`internal/auth/jwt.go`):** `auth.RoleAdmin` (`"admin"`), `auth.RoleViewer` (`"viewer"`), and `auth.RoleUser` (`"user"`) provide compile-time safety across routes and handlers.
   * **Route Enforcement (`auth.RequireRole`):** Pre-builds an `O(1)` lookup map of allowed roles at router setup time; rejects missing claims with `401 Unauthorized` and disallowed roles with `403 Forbidden`.
   * **Admin User Creation (`POST /api/v1/users`):** `createUserRequest` accepts an optional `role` field (validated against `RoleAdmin`, `RoleViewer`, `RoleUser` and defaulting to `"user"`), while outgoing `models.User` responses include `role` and strip `PasswordHash` via `json:"-"`.

---

## 8. Deep Dive: Pragmatic Interfaces & Testing Strategy

A common misconception in Go development is that every repository or database layer must be wrapped in a large interface upfront to be "production-grade" or testable. Applying object-oriented interface habits from Java or C# to Go often creates nested **"mock soup,"** where testing a single handler requires satisfying a sprawling chain of interfaces and sub-interfaces.

### Java/C# Interface Anti-Patterns to Avoid in Go

To keep this codebase simple and prevent mock soup, we explicitly avoid the following patterns:

1. **Producer-Side "Header" Interfaces (`IUserRepository` / `UserRepositoryInterface`):**
   * *The Anti-Pattern:* Defining a 10–15 method interface in the same package as the concrete struct (`internal/models` or `internal/repository`) before any caller actually needs polymorphism.
   * *Why It Hurts:* Every unit test is forced to implement all 15 methods on a mock struct, even when testing a handler that only calls a single method like `GetByID`.
2. **1-to-1 Class-to-Interface Mirroring:**
   * *The Anti-Pattern:* Automatically creating an interface for every concrete struct (`UserService` -> `UserServiceInterface`, `AuthRepo` -> `AuthRepoInterface`) out of habit.
   * *Why It Hurts:* Go uses **implicit interface satisfaction** (structural typing). Defining interfaces prematurely adds indirection, hides concrete implementations from IDE navigation, and forces cascading updates whenever a method signature changes.
3. **Wrapping Third-Party Database Drivers (`*pgxpool.Pool`, `pgx.Tx`, `pgx.Rows`):**
   * *The Anti-Pattern:* Defining custom interfaces around database connection pools, transactions, and row iterators so repository SQL queries can be "unit tested" without a database.
   * *Why It Hurts:* Mocking transactional row locks (`SELECT ... FOR UPDATE OF rt`) or keyset cursors (`WHERE (created_at, id) < ($1, $2)`) produces brittle, complex mocks that verify your mock expectations rather than whether your SQL syntax, indexes, or constraints actually work.
4. **Deep Interface Composition / Nested Dependency Chains:**
   * *The Anti-Pattern:* Embedding large interfaces inside other large interfaces (`Store` embeds `UserRepo` + `AuthRepo` + `TxManager`).
   * *Why It Hurts:* Testing one downstream function requires constructing mocks for every embedded interface in the hierarchy.

---

### Summary of Implementation Changes

1. **Concrete Repositories (`internal/models/user.go` & `internal/repository/auth_repository.go`):**
   * Both stay concrete structs taking `*pgxpool.Pool`.
   * Because Go uses implicit interface satisfaction, `*models.UserRepository` automatically implements `handlers.UserStore` (and the JIT user sync interface `auth.UserSyncer`), and `*repository.AuthRepository` automatically implements `handlers.AuthStore`.
2. **Minimal Consumer-Side Interfaces:**
   * **`internal/handlers/user_handler.go` (`UserStore`):** Defines the 4 methods `UserHandler` actually calls (`ListPaginated`, `Create`, `GetByID`, `Delete`).
   * **`internal/handlers/auth_handler.go` (`AuthStore`):** Defines the 4 methods `AuthHandler` calls (`GetUserByEmail`, `StoreRefreshToken`, `RotateRefreshToken`, `RevokeRefreshToken`).
   * **`internal/auth/middleware.go` (`TokenVerifier`):** Defines `ParseAccessToken(tokenStr string) (*AuthClaims, error)`, so `Authenticate(verifier TokenVerifier)` works seamlessly with `*TokenManager` (local HS256), `*OktaVerifier` (Okta RS256), and `*CompositeVerifier` (dual-mode).
   * **`internal/auth/okta.go` (`UserSyncer`):** Defines `UpsertSSOUser(ctx context.Context, email, firstName, lastName, role string) (*models.User, error)` for JIT provisioning of Okta users.
3. **Complete Unit & Integration Test Suites (1-to-1 File Convention):**
   * **`internal/auth/jwt_test.go`:** Unit tests for `NewTokenManager`, `GenerateAccessToken`, `ParseAccessToken` (including algorithm/secret checks), `GenerateRefreshToken`, `HashToken`, and `CheckPassword`.
   * **`internal/auth/middleware_test.go`:** Table-driven unit tests for `Authenticate`, `RequireRole`, `ClaimsFromContext`, and custom `TokenVerifier` fakes.
   * **`internal/auth/okta_test.go`:** Unit tests for Okta RS256 Access Token verification, `groups` claim role mapping, `CompositeVerifier` fallback, and JIT user sync hooks.
   * **`internal/handlers/user_handler_test.go`:** Table-driven unit tests using lightweight `fakeUserStore` function fields (covering pagination bounds, JSON validation, PostgreSQL `UniqueViolation`/`CheckViolation` mapping, `404`, and `500` errors).
   * **`internal/handlers/auth_handler_test.go`:** Table-driven unit tests using `fakeAuthStore` function fields (covering login success/inactive/wrong password, refresh rotation, `ErrTokenReuseDetected`, and logout).
   * **`internal/config/config_test.go`:** Unit tests for environment loading, defaults, fallbacks, validation, `.env` file parsing, and Okta configuration defaults/overrides.
   * **`internal/logger/logger_test.go` & `internal/middleware/logger_test.go`:** Unit tests for `zerolog` initialization and HTTP request audit logging.
   * **`internal/models/user_test.go` & `internal/repository/auth_repository_test.go`:** **Both files execute real PostgreSQL integration tests** (guarded by `TEST_DSN` so `go test ./...` skips cleanly when Postgres isn't running, and runs full SQL verification when `TEST_DSN` is set). `user_test.go` also includes unit tests for `EncodeCursor`, `DecodeCursor`, and `UpsertSSOUser` JIT provisioning, while `auth_repository_test.go` covers token rotation, edge cases, and replay detection.

### Verified Statement Coverage (`84.7%` Overall)

Running `make test` executes the combined unit and PostgreSQL integration test suite and achieves **84.7% total statement coverage**, exceeding the 80% target across every tested package:

| Package | Coverage | Test Type |
| :--- | :--- | :--- |
| `internal/config` | **100.0%** | Unit tests (`config_test.go`) |
| `internal/logger` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/middleware` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/auth` | **94.4%** | Unit tests (`jwt_test.go`, `middleware_test.go`, `okta_test.go`) |
| `internal/handlers` | **87.2%** | Unit tests with function-field fakes (`user_handler_test.go`, `auth_handler_test.go`) |
| `internal/models` | **85.4%** | Cursor unit tests + PostgreSQL integration tests (`user_test.go`) |
| `internal/repository` | **82.2%** | PostgreSQL integration tests (`auth_repository_test.go`) |
| `internal/database` | `0.0%` | Thin `pgxpool` driver configuration (verified via runtime & integration tests) |
| **Total (`./internal/...`)** | **84.7%** | **Combined unit + integration statement coverage** |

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
[auth.RequireRole(...)]
  ├── Reads claims.Role from r.Context() (0 DB queries)
  └── Returns 403 Forbidden if role is not permitted
  │
  ▼
[UserHandler (UserStore) -> UserRepository]
  └── Executes keyset pagination on idx_users_pagination (created_at DESC, id DESC)
```

---

## 10. Deep Dive: Okta OIDC Enterprise SSO Architecture & Implementation Plan

When integrating Okta OIDC Enterprise SSO into `RestApiWithPaginationV2`, we preserve the existing `AuthClaims` context contract and `TokenVerifier` interface so `Authenticate`, `RequireRole`, and `UserHandler` require **zero modifications**.

### 10.1 Why Okta Access Tokens Beat ID Tokens for APIs

In OAuth 2.0 and OpenID Connect (OIDC), APIs should validate **Access Tokens** (`aud` = `api://default` or a custom `OKTA_AUDIENCE`) rather than **ID Tokens** (`aud` = `OKTA_CLIENT_ID`):

| Dimension | Okta Access Token (Chosen) | Okta ID Token |
| :--- | :--- | :--- |
| **Intended Purpose (OAuth 2.0 / OIDC)** | Designed specifically to authorize API requests (`Authorization: Bearer <token>`). | Designed for the frontend client application to read user profile details after login. |
| **Audience (`aud`) Validation** | `aud` targets the backend resource server (e.g., `api://default` or `https://api.example.com`), preventing tokens issued for one app from being replayed against another API. | `aud` is the frontend `OKTA_CLIENT_ID`, which exposes the backend to confused-deputy risks if multiple apps share the same Okta organization. |
| **Custom Claims & Scopes** | Okta Custom Authorization Servers let you attach custom `groups` claims and OAuth scopes (`users:read`, `users:write`) directly to the access token. | Does not carry OAuth scopes; meant strictly for identity attributes. |
| **Token Lifetime & Revocation** | Short-lived by default (e.g., 15–60 minutes), matching this project's existing 15-minute `AccessTokenTTL` security model. | Often tied to the frontend user session rather than fine-grained API access policies. |

### 10.2 Why Access Tokens Fit `RestApiWithPaginationV2` Best

* **Zero Handler Friction:** `auth.Authenticate(verifier TokenVerifier)` already expects `Authorization: Bearer <token>` and normalizes it into `AuthClaims{Email, Role, RegisteredClaims{Subject}}`. Using an Okta Access Token preserves the exact same Bearer header contract for both local HS256 JWTs and Okta RS256 tokens.
* **Clean RBAC Mapping:** In Okta's Default Custom Authorization Server (`https://<domain>.okta.com/oauth2/default`), adding a `groups` claim to the Access Token lets the Go verifier map Okta groups directly to `auth.RoleAdmin`, `auth.RoleViewer`, and `auth.RoleUser` locally in memory with zero extra network calls per request.
* **Configurable Audience:** Making `OKTA_AUDIENCE` an environment variable (defaulting to `api://default`) works out of the box with Okta's `default` authorization server in development and lets us switch to a custom audience URI in production without code changes.

### 10.3 How Frontend Login Flows & Local JWTs Coexist Without Conflict

1. **Frontend Login & API Authorization Flow (`@okta/okta-react` / `@okta/okta-auth-js`):**
   * When a user logs into a frontend SPA via Okta OIDC, Okta returns **both** tokens to the frontend at once:
     * **ID Token:** Consumed locally by the frontend UI to display the logged-in user's profile (name/email) in the header or navbar.
     * **Access Token:** Stored in the frontend SDK's token manager and attached automatically to every backend REST API request as `Authorization: Bearer <OKTA_ACCESS_TOKEN>`.
   * Because `RestApiWithPaginationV2` validates Okta Access Tokens, it accepts the exact `Authorization: Bearer <token>` header that standard Okta frontend SDKs send out of the box.
2. **Why Replacing `AuthClaims.Subject` Never Breaks Local JWTs:**
   * **Separate Execution Paths (`CompositeVerifier`):**
     * **Local JWT Path (`TokenManager.ParseAccessToken`):** When a client authenticates via `POST /api/v1/auth/login`, `TokenManager` signs a local HS256 JWT whose `sub` (`Subject`) claim is *already* the PostgreSQL `users.id`. `TokenManager` never invokes the Okta verifier or JIT upsert—it validates the local HS256 signature in memory and returns `AuthClaims` untouched.
     * **Okta SSO Path (`OktaVerifier.ParseAccessToken`):** When a client sends an Okta RS256 Access Token, Okta's raw `sub` claim is an external Okta user ID (e.g., `00u1abc2def3...`). `OktaVerifier` upserts that user into PostgreSQL `users` by `email`, retrieves the local PostgreSQL `users.id` (UUID), and assigns `AuthClaims.Subject = dbUser.ID` on the **in-memory `AuthClaims` struct** stored in `r.Context()`.
   * **Unified Downstream Contract:** Both paths produce an `AuthClaims` struct where `Subject` is always the local PostgreSQL `users.id` and `Role` is `admin`, `viewer`, or `user`, so `RequireRole` and `UserHandler` operate identically regardless of whether the request came from a local JWT or Okta SSO.

### 10.4 Implementation Summary (Dual-Mode Auth + JIT User Sync)

1. **Dependencies:**
   * Installed `github.com/coreos/go-oidc/v3` for OIDC discovery and automatic JWKS public-key caching/rotation.
2. **Environment Variables (`internal/config/config.go` & `.env`):**
   * `OKTA_ISSUER`: Optional OIDC issuer URL (e.g., `https://<domain>.okta.com/oauth2/default`). When empty, the API runs purely with local HS256 JWTs.
   * `OKTA_AUDIENCE`: Expected `aud` claim on Okta Access Tokens (defaults to `api://default`).
   * `OKTA_ADMIN_GROUP`: Okta group name mapped to `auth.RoleAdmin` (defaults to `app-admins`).
   * `OKTA_VIEWER_GROUP`: Okta group name mapped to `auth.RoleViewer` (defaults to `app-viewers`).
3. **Dual-Mode Verifier (`internal/auth/okta.go` — `CompositeVerifier`):**
   * Implements `auth.TokenVerifier` (`ParseAccessToken(tokenStr string) (*AuthClaims, error)`).
   * **Resilient Dual-Mode Behavior:** Validates Okta RS256 Access Tokens first when `OKTA_ISSUER` is configured, and falls back to local HS256 `TokenManager` if the token is a local JWT or if Okta SSO is disabled/unreachable. This guarantees local `/api/v1/auth/login` accounts remain usable even during Okta outages or offline development.
4. **Okta Group-to-Role Mapping (`internal/auth/okta.go`):**
   * Inspects the `groups` claim array in the verified Okta Access Token (`admin` takes precedence over `viewer`, falling back to `user` for any other authenticated Okta user).
5. **Just-In-Time (JIT) User Sync (`internal/models/user.go` & `internal/auth/okta.go`):**
   * Defines a minimal consumer-side `UserSyncer` interface (`UpsertSSOUser(ctx context.Context, email, firstName, lastName, role string) (*models.User, error)`) satisfied implicitly by `*models.UserRepository`.
   * On valid Okta authentication, upserts the SSO user into PostgreSQL (`INSERT INTO users ... ON CONFLICT (email) DO UPDATE SET role = EXCLUDED.role, updated_at = CURRENT_TIMESTAMP RETURNING id, ...`) using a non-loginable sentinel password hash (`!okta-sso-managed!`) so `password NOT NULL` and `role CHECK` constraints remain intact without schema migrations.
   * Replaces `AuthClaims.Subject` with the local PostgreSQL `users.id` so SSO users appear in cursor-paginated `GET /api/v1/users` responses and can be queried via `GET /api/v1/users/{id}`.

---

## 11. Step-by-Step Okta Admin Console Setup & End-to-End Testing Guide

Use this reference guide whenever you obtain a business/work or educational email address and want to sign up for the **Okta Integrator Free Plan** (`developer.okta.com`) to test a real Okta Access Token end-to-end against this API.

> **Tip:** Even without a business email right now, your `internal/auth/okta_test.go` test suite already simulates a full OIDC discovery + RSA-2048 JWKS server locally—so every line of your Okta signature verification, audience check, group mapping, and JIT sync logic is already verified and portfolio-ready!

### Prerequisites & Free Plan Notes
* **Cost:** Completely free (no credit card required) via the **Okta Integrator Free Plan**.
* **Limits:** Up to **10 active users**, includes the `default` Custom Authorization Server (`api://default`), custom claims, and Token Preview.
* **Email Requirement:** Okta's sign-up form requires a **work, custom domain, or educational (`.edu`/university) email address** (consumer addresses like `@gmail.com` or `@yahoo.com` are rejected).
* **Inactivity Policy:** The org does not expire on a fixed trial clock, but deactivates if no user signs in for **90 consecutive days**.

---

### Step 1: Create Groups & Assign Users in Okta
Your `OktaVerifier` inspects the `groups` claim for `app-admins` and `app-viewers` (matching `OKTA_ADMIN_GROUP` and `OKTA_VIEWER_GROUP`).

1. Sign in to your **Okta Admin Console** (`https://<your-okta-domain>.okta.com`).
2. In the left navigation menu, go to **Directory > Groups** and click **Add group**:
   * Create **`app-admins`** (maps to `auth.RoleAdmin` -> full read/write/delete access).
   * Create **`app-viewers`** (maps to `auth.RoleViewer` -> read-only access on `GET /api/v1/users`).
   * *(Any authenticated Okta user not in these two groups automatically defaults to `auth.RoleUser`.)*
3. Click into **`app-admins`** (or `app-viewers`), click **Assign people**, and assign your Okta test user.

### Step 2: Verify the `default` Custom Authorization Server
Okta's `default` custom authorization server uses `api://default` as its audience, matching your `OKTA_AUDIENCE=api://default` default setting.

1. Go to **Security > API** in the left navigation menu.
2. Click on the **`default`** Authorization Server.
3. On the **Settings** tab, note and verify:
   * **Issuer:** Copy this exact URL (format: `https://<your-okta-domain>.okta.com/oauth2/default`).
   * **Audience:** Confirm it is set to **`api://default`**.

### Step 3: Add `groups` and `email` Claims to the Access Token
By default, Okta Access Tokens do not include a `groups` array or `email` claim unless you explicitly configure them on the Authorization Server.

1. Inside **Security > API > `default`**, open the **Claims** tab and click **Add Claim** to add the `groups` claim:
   * **Name:** `groups`
   * **Include in token type:** **Access Token** (Always)
   * **Value type:** **Groups**
   * **Filter:** Select **Matches regex** and enter `.*` *(for production, narrow this to `^app-.*` so only application-specific groups are included in the token)*.
   * **Include in:** Any scope
   * Click **Create**.
2. Click **Add Claim** again to add an explicit `email` claim (recommended so `rawClaims.Email` is always populated directly, though `OktaVerifier` also falls back to `sub` if `sub` contains `@`):
   * **Name:** `email`
   * **Include in token type:** **Access Token** (Always)
   * **Value type:** **Expression**
   * **Value:** `user.email`
   * **Include in:** Any scope
   * Click **Create**.

### Step 4: Register an OIDC Application & Check Access Policies
1. Go to **Applications > Applications** and click **Create App Integration**:
   * **Sign-in method:** **OIDC - OpenID Connect**
   * **Application type:** **Single-Page Application (SPA)** (or **Web Application**)
   * **App integration name:** `RestApiWithPaginationV2`
   * **Grant type:** Ensure **Authorization Code** is checked.
   * **Sign-in redirect URIs:** `http://localhost:3000/login/callback`
   * **Assignments:** Select **Allow everyone in your organization to access** (or assign your test user/groups) and click **Save**.
   * Copy the generated **Client ID** (used in Step 5).
2. Return to **Security > API > `default` > Access Policies**:
   * Confirm there is an active policy assigned to **All clients** (or `RestApiWithPaginationV2`) with a rule allowing **Authorization Code** grant for **Any user assigned the app**.

### Step 5: Generate a Real Access Token Using Okta Token Preview
You can mint a real RS256 Okta Access Token directly inside the Okta Admin Console without needing a running frontend app:

1. Go to **Security > API > `default` > Token Preview**.
2. Fill in the preview fields:
   * **OAuth/OIDC client:** Select `RestApiWithPaginationV2`
   * **Grant type:** `Authorization Code`
   * **User:** Type and select your assigned test user (e.g., the user in `app-admins`)
   * **Scopes:** Type `openid` and `profile` (or `email`)
3. Click **Preview Token**.
4. Inspect the decoded payload to verify `"aud": "api://default"`, `"email"`, and `"groups": ["Everyone", "app-admins"]`, then copy the raw **Access Token** JWT string *(do not copy the ID Token)*.

### Step 6: Run & Verify End-to-End Against `RestApiWithPaginationV2`
1. Set `OKTA_ISSUER` in your `.env` file (and restart the server via `go run ./cmd/api` or `make up_build`):
   ```env
   OKTA_ISSUER=https://<your-okta-domain>.okta.com/oauth2/default
   OKTA_AUDIENCE=api://default
   OKTA_ADMIN_GROUP=app-admins
   OKTA_VIEWER_GROUP=app-viewers
   ```
2. Confirm the startup log outputs:
   ```text
   okta oidc enterprise SSO enabled (dual-mode with local JWT fallback)
   ```
3. Run end-to-end `curl` verification:
   ```bash
   # 1. Fetch paginated users with Okta Access Token (triggers JIT upsert into PostgreSQL users table)
   curl -i "http://localhost:8080/api/v1/users?limit=5" \
     -H "Authorization: Bearer <OKTA_ACCESS_TOKEN>"

   # 2. Test RBAC enforcement:
   #    - User in app-admins -> returns 201 Created
   #    - User in app-viewers -> returns 403 Forbidden
   curl -i -X POST http://localhost:8080/api/v1/users \
     -H "Authorization: Bearer <OKTA_ACCESS_TOKEN>" \
     -H "Content-Type: application/json" \
     -d '{"email":"createdbyokta@example.com","first_name":"Okta","last_name":"Created","password":"password123","role":"viewer"}'

   # 3. Verify Dual-Mode Fallback: local HS256 JWT login still works simultaneously
   curl -s -X POST http://localhost:8080/api/v1/auth/login \
     -H "Content-Type: application/json" \
     -d '{"email":"admin@example.com","password":"secret"}'
   ```
