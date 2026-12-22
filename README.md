# RestApiWithPaginationV2

A production-ready Go REST API featuring **cursor-based (keyset) pagination**, **JWT session authentication with atomic refresh-token rotation and replay detection**, **role-based access control (RBAC)**, **pragmatic consumer-side interfaces with 83.2% test coverage**, and a planned roadmap for **Okta OIDC enterprise SSO**.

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
10. [Planned Next Phase: Okta OIDC Integration](#10-planned-next-phase-okta-oidc-integration)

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
| **Planned: Enterprise SSO** | `coreos/go-oidc/v3` + `golang.org/x/oauth2` | Will verify Okta RS256 ID/Access tokens locally via cached JWKS public keys and normalize claims into the existing `AuthClaims` context struct via `TokenVerifier`. |

---

## 2. Project Directory Layout

```text
RestApiWithPaginationV2/
├── cmd/api/
│   ├── main.go                       # Loads config, initializes logger, DB pool, TokenManager, repos & handlers
│   └── routes.go                     # Configures top-level CORS/logging middlewares & role-protected Chi route groups
├── internal/
│   ├── auth/
│   │   ├── jwt.go                    # TokenManager, AuthClaims (Email, Role, Subject), RoleAdmin/RoleViewer/RoleUser constants
│   │   ├── jwt_test.go               # Unit tests for TokenManager, JWT signing/parsing, refresh tokens & bcrypt
│   │   ├── middleware.go             # TokenVerifier interface, Authenticate() & RequireRole() middlewares + ClaimsFromContext()
│   │   └── middleware_test.go        # Table-driven unit tests for Authenticate(), RequireRole() & custom TokenVerifier fakes
│   ├── config/
│   │   ├── config.go                 # Loads ENV, LOG_LEVEL, Server, Database, CORS, and JWT_SECRET (>= 32 chars)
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
│   │   ├── user.go                   # User struct (with Role), EncodeCursor/DecodeCursor, concrete UserRepository
│   │   └── user_test.go              # Cursor unit tests + PostgreSQL integration tests (guarded by TEST_DSN)
│   └── repository/
│       ├── auth_repository.go        # Concrete AuthRepository: GetUserByEmail, Store/Rotate/RevokeRefreshToken
│       └── auth_repository_test.go   # PostgreSQL integration tests for token rotation & replay detection (guarded by TEST_DSN)
├── DatabaseQuery.sql                 # PostgreSQL schema (users with role CHECK constraint, refresh_tokens, indexes) & seed users
├── Dockerfile
├── Makefile                          # Automation targets (up, up_build, down, test_db_init, docker_test_db_init, test_unit, test)
├── .env                              # Local environment variables (DSN, JWT_SECRET, ALLOWED_ORIGINS, etc.)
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
| `make test` | `TEST_DSN="postgres://postgres:postgres@localhost:5432/users_test?sslmode=disable" go test -coverprofile=coverage.out ./internal/...` | Runs the complete unit + PostgreSQL integration test suite, prints total statement coverage (`83.2%`), and removes `coverage.out`. |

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
| `POST` | `/api/v1/auth/login` | Public | Authenticates user credentials; returns 15m Access JWT (with `role` claim) + 7d Refresh Token |
| `POST` | `/api/v1/auth/refresh` | Public | Atomically rotates refresh token and issues a new token pair |
| `POST` | `/api/v1/auth/logout` | Public | Revokes the entire session `family_id` tied to the submitted refresh token |
| `GET` | `/api/v1/users?cursor=&limit=` | Authenticated (`admin`, `viewer`, `user`) | Cursor-paginated user list sorted by `created_at DESC, id DESC` |
| `GET` | `/api/v1/users/{id}` | Authenticated (`admin`, `viewer`, `user`) | Fetches a single user by ID (includes `role` in response) |
| `POST` | `/api/v1/users` | Admin Only (`admin`) | Creates a new user with bcrypt-hashed password and validated `role` (defaults to `user`) |
| `DELETE` | `/api/v1/users/{id}` | Admin Only (`admin`) | Deletes a user by ID (cascades to `refresh_tokens`) |

### Quick Verification Flow (`curl`) — Including RBAC Checks

```bash
# 1. Login as Admin (admin@example.com -> role: "admin")
curl -s -X POST http://localhost:8080/api/v1/auth/login   -H "Content-Type: application/json"   -d '{"email":"admin@example.com","password":"secret"}'

# 2. Fetch paginated users (200 OK for admin, viewer, or user)
curl -s "http://localhost:8080/api/v1/users?limit=2"   -H "Authorization: Bearer <ADMIN_ACCESS_TOKEN>"

# 3. Create a new user with explicit role as Admin (201 Created)
curl -s -X POST http://localhost:8080/api/v1/users   -H "Authorization: Bearer <ADMIN_ACCESS_TOKEN>"   -H "Content-Type: application/json"   -d '{"email":"newviewer@example.com","first_name":"Jane","last_name":"Doe","password":"password123","role":"viewer"}'

# 4. Login as Viewer (admin2@example.com -> role: "viewer") and verify 403 Forbidden on write routes
curl -s -X POST http://localhost:8080/api/v1/auth/login   -H "Content-Type: application/json"   -d '{"email":"admin2@example.com","password":"secret"}'

curl -i -X DELETE http://localhost:8080/api/v1/users/<USER_ID>   -H "Authorization: Bearer <VIEWER_ACCESS_TOKEN>"

# 5. Rotate refresh token
curl -s -X POST http://localhost:8080/api/v1/auth/refresh   -H "Content-Type: application/json"   -d '{"refresh_token":"<REFRESH_TOKEN>"}'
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

1. **Zero Changes to Concrete Repositories (`internal/models/user.go` & `internal/repository/auth_repository.go`):**
   * Both stay concrete structs taking `*pgxpool.Pool`.
   * Because Go uses implicit interface satisfaction, `*models.UserRepository` automatically implements `handlers.UserStore` and `*repository.AuthRepository` automatically implements `handlers.AuthStore`.
   * `cmd/api/main.go` wiring requires zero modifications, and `internal/database/postgres.go` remains a thin `pgxpool` setup without artificial mocks.
2. **Minimal Consumer-Side Interfaces:**
   * **`internal/handlers/user_handler.go` (`UserStore`):** Defines the 4 methods `UserHandler` actually calls (`ListPaginated`, `Create`, `GetByID`, `Delete`).
   * **`internal/handlers/auth_handler.go` (`AuthStore`):** Defines the 4 methods `AuthHandler` calls (`GetUserByEmail`, `StoreRefreshToken`, `RotateRefreshToken`, `RevokeRefreshToken`).
   * **`internal/auth/middleware.go` (`TokenVerifier`):** Defines `ParseAccessToken(tokenStr string) (*AuthClaims, error)`, so `Authenticate(verifier TokenVerifier)` works with `*TokenManager` today and your Okta verifier in Phase 4.
3. **Complete Unit & Integration Test Suites (1-to-1 File Convention):**
   * **`internal/auth/jwt_test.go`:** Unit tests for `NewTokenManager`, `GenerateAccessToken`, `ParseAccessToken` (including algorithm/secret checks), `GenerateRefreshToken`, `HashToken`, and `CheckPassword`.
   * **`internal/auth/middleware_test.go`:** Table-driven unit tests for `Authenticate`, `RequireRole`, `ClaimsFromContext`, and custom `TokenVerifier` fakes.
   * **`internal/handlers/user_handler_test.go`:** Table-driven unit tests using lightweight `fakeUserStore` function fields (covering pagination bounds, JSON validation, PostgreSQL `UniqueViolation`/`CheckViolation` mapping, `404`, and `500` errors).
   * **`internal/handlers/auth_handler_test.go`:** Table-driven unit tests using `fakeAuthStore` function fields (covering login success/inactive/wrong password, refresh rotation, `ErrTokenReuseDetected`, and logout).
   * **`internal/config/config_test.go`:** Unit tests for environment loading, defaults, fallbacks, validation, and `.env` file parsing.
   * **`internal/logger/logger_test.go` & `internal/middleware/logger_test.go`:** Unit tests for `zerolog` initialization and HTTP request audit logging.
   * **`internal/models/user_test.go` & `internal/repository/auth_repository_test.go`:** **Both files execute real PostgreSQL integration tests** (guarded by `TEST_DSN` so `go test ./...` skips cleanly when Postgres isn't running, and runs full SQL verification when `TEST_DSN` is set). `user_test.go` also includes unit tests for `EncodeCursor` and `DecodeCursor`.

### Verified Statement Coverage (`83.2%` Overall)

Running `make test` executes the combined unit and PostgreSQL integration test suite and achieves **83.2% total statement coverage**, exceeding the 80% target:

| Package | Coverage | Test Type |
| :--- | :--- | :--- |
| `internal/config` | **100.0%** | Unit tests (`config_test.go`) |
| `internal/logger` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/middleware` | **100.0%** | Unit tests (`logger_test.go`) |
| `internal/auth` | **96.6%** | Unit tests (`jwt_test.go`, `middleware_test.go`) |
| `internal/handlers` | **87.2%** | Unit tests with function-field fakes (`user_handler_test.go`, `auth_handler_test.go`) |
| `internal/models` | **86.8%** | Cursor unit tests + PostgreSQL integration tests (`user_test.go`) |
| `internal/repository` | **79.1%** | PostgreSQL integration tests (`auth_repository_test.go`) |
| `internal/database` | `0.0%` | Thin `pgxpool` driver configuration (verified via runtime & integration tests) |
| **Total (`./internal/...`)** | **83.2%** | **Combined unit + integration statement coverage** |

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
  ├── Validates Bearer JWT signature & expiry (Local HS256 now; Okta RS256 in Phase 4)
  └── Stores AuthClaims{Email, Role, RegisteredClaims{Subject: UserID}} in r.Context()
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

## 10. Planned Next Phase: Okta OIDC Integration

When adding enterprise SSO with Okta in the next stage, preserve the existing `AuthClaims` context contract and `TokenVerifier` interface so `Authenticate`, `RequireRole`, and `UserHandler` require **zero modifications**:

1. **Dependencies:** Install `github.com/coreos/go-oidc/v3` and `golang.org/x/oauth2`.
2. **Environment Variables (`config.go` & `docker-compose.yml`):**
   * Add `AUTH_PROVIDER` (`local` or `okta`), `OKTA_ISSUER` (`https://<domain>.okta.com/oauth2/default`), and `OKTA_CLIENT_ID`.
3. **JWKS Verifier (`internal/auth/okta.go`):**
   * Initialize `oidc.NewProvider(ctx, cfg.Okta.Issuer)` once in `cmd/api/main.go` so public signing keys are cached and refreshed automatically in the background.
   * Implement `ParseAccessToken(tokenStr string) (*AuthClaims, error)` on the Okta verifier so it satisfies `auth.TokenVerifier` directly.
4. **Unified Middleware & JIT User Sync (`internal/auth/middleware.go`):**
   * Verify incoming RS256 Okta tokens with `verifier.Verify(r.Context(), rawToken)`, map Okta's `groups` claim to internal roles (`admin`, `viewer`, `user`), and inject the exact same `AuthClaims` struct into `r.Context()`.
   * Optionally upsert Okta users into PostgreSQL (`INSERT INTO users ... ON CONFLICT (email) DO UPDATE`) so SSO users appear in cursor-paginated `GET /api/v1/users` queries.
