# Database Migration Tools & Policy for Go REST APIs and Microservices

For most Go REST APIs and microservices, **Goose** (`pressly/goose`) is recommended as the migration tool alongside an **Expand-and-Contract (zero-downtime) policy** executed via CI/CD or Kubernetes init-containers/jobs.

---

## 1. Best Migration Tools in Go

Goose hits the sweet spot between simplicity, native Go embedding (`embed.FS`), and active maintenance. Here is how the top options compare:

| Tool | Best For | Key Advantage | Trade-off |
| :--- | :--- | :--- | :--- |
| **Goose (`pressly/goose`)** | Most REST APIs & microservices | Supports both SQL and Go code migrations; easy to embed in your binary. | Slightly more verbose file headers (`-- +goose Up`). |
| **golang-migrate** | Multi-language teams / CLI-heavy workflows | Massive database support; standard plain `.up.sql` / `.down.sql` files. | Go-based data migrations are harder to write; codebase moves slower. |
| **Atlas (`ariga.io/atlas`)** | Complex schemas & strict CI/CD checks | Declarative schemas (like Terraform for DBs) and built-in migration linting. | Steeper learning curve; advanced features require a paid tier. |
| **Tern (`jackc/tern`)** | PostgreSQL-only stacks | Built by the creator of `pgx`; supports Go templating inside SQL files. | Only works with PostgreSQL. |

### Why Pick Goose?
You can compile your `.sql` files directly into your Go binary using Go's `embed` package, which eliminates the hassle of copying SQL folders into minimal Docker images (such as `scratch` or `distroless`).

---

## 2. Execution Policy: How to Run Migrations

In a microservices architecture, **never run migrations automatically inside your application's `main()` startup** if you run multiple replicas. Two pods starting simultaneously will race to lock the database.

Instead, choose one of these two execution patterns:

* **CI/CD Pipeline Step (Recommended):** Run the migration CLI as a dedicated deployment step right before rolling out the new service version.
* **Kubernetes Init-Container / Job:** Run a single pre-deployment Kubernetes `Job` (e.g., via Helm hooks or ArgoCD `PreSync`) that completes before the new pods spin up.

---

## 3. Schema Change Policy: Zero-Downtime ("Expand & Contract")

Because microservices roll out gradually (blue/green or rolling updates), your old code and new code will talk to the same database at the same time. Breaking changes will cause 500 errors during deployment.

Follow these strict rules:

1. **Always backward-compatible:** New database changes must never break the *currently running* version of your API.
2. **Never rename or drop columns directly:** Use the 3-step Expand-and-Contract pattern instead:
   * **Release 1 (Expand):** Add the new column (nullable or with a default). Update your Go service to write to *both* the old and new columns, while reading from the old one.
   * **Release 2 (Migrate & Switch):** Backfill existing rows with a background script. Update your Go service to read from the new column.
   * **Release 3 (Contract):** Stop writing to the old column, then drop it in a final migration.
3. **Avoid table locks:** On large tables (especially in Postgres or MySQL), create indexes concurrently (`CREATE INDEX CONCURRENTLY`) and add constraints without validating existing rows immediately (`NOT VALID`).
4. **Skip `down` migrations in production:** Rolling back a destructive migration in production rarely works cleanly and risks data loss. Treat production migrations as **forward-only**—if a migration breaks something, deploy a new "fix-forward" migration instead.
5. **Enforce linting in CI:** Use a linter (like `atlas migrate lint` or `squawk` for Postgres) in your pull requests to automatically block dangerous operations like `DROP COLUMN` or full-table rewrites.
