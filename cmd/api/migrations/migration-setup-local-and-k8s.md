# Standalone Database Migration Setup (`goose` + Docker + Kubernetes)

With a standalone migration container (`kukymbr/goose-docker`), your `main.go` and application binary stay 100% untouched. You control `up` and `down` migrations locally via **Docker Compose / `Makefile` commands** and in Kubernetes via a **custom migration Docker image** run as a `Job`.

---

## 1. Local Setup (`docker-compose.yml` + `Makefile`)

### Update `docker-compose.yml`

Add a `migrate` service using `profiles: ["tools"]` so `docker compose up` doesn't accidentally auto-run it unless invoked explicitly (or omit `profiles` if you want `up` to run automatically on startup). Also add a `healthcheck` on `postgres` so the migration container waits until PostgreSQL is ready:

```yaml
services:
  restapiwithpagination:
    build:
      context: ./../RestApiWithPagination
      dockerfile: ./../RestApiWithPagination/RestApiWithPagination.dockerfile
    restart: always
    ports:
      - "8081:80"
    deploy:
      mode: replicated
      replicas: 1
    environment:
      DSN: "host=postgres port=5432 user=postgres password=password dbname=users sslmode=disable timezone=UTC connect_timeout=5"

  postgres:
    image: 'postgres:14.5'
    ports:
      - "5432:5432"
    deploy:
      mode: replicated
      replicas: 1
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: password
      POSTGRES_DB: users
    volumes:
      - ./db-data/postgres/:/var/lib/postgresql/data/
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres -d users"]
      interval: 3s
      timeout: 3s
      retries: 5

  migrate:
    image: kukymbr/goose-docker:latest
    profiles: ["tools"]
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      GOOSE_DRIVER: postgres
      GOOSE_DBSTRING: "host=postgres port=5432 user=postgres password=password dbname=users sslmode=disable"
    volumes:
      - ./migrations:/migrations
```

### Add `up` and `down` Commands to Your `Makefile`

Append these targets to your existing `Makefile` so you can create, apply, inspect, and roll back migrations with single commands:

```makefile
## migrate_create: creates a new SQL migration file (usage: make migrate_create name=add_phone_column)
migrate_create:
	docker compose run --rm migrate create $(name) sql

## migrate_up: applies all pending migrations
migrate_up:
	docker compose run --rm migrate up

## migrate_down: rolls back the most recent migration by 1 step
migrate_down:
	docker compose run --rm migrate down

## migrate_status: shows applied and pending migrations
migrate_status:
	docker compose run --rm migrate status
```

### Local Command Reference

* **Create a new migration:** `make migrate_create name=create_users_table`
* **Apply all pending migrations:** `make migrate_up`
* **Roll back the last migration:** `make migrate_down`
* **Check current migration version:** `make migrate_status`

---

## 2. Kubernetes Setup (Custom Migration Image + `Job`)

In Kubernetes, you shouldn't rely on host volume mounts (`./migrations:/migrations`). Instead, bundle your `migrations/` folder into a tiny custom Dockerfile alongside your application Dockerfile.

### `migrations.dockerfile`

```dockerfile
FROM kukymbr/goose-docker:latest

COPY ./migrations /migrations
```

### Running `up` in Kubernetes (Pre-Deploy `Job`)

Before deploying a new version of `restapiwithpagination`, apply a Kubernetes `Job` that runs `goose up`:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: users-db-migrate-up
spec:
  backoffLimit: 3
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: goose-migrate
          image: your-registry/users-migrations:latest
          args: ["up"]
          env:
            - name: GOOSE_DRIVER
              value: "postgres"
            - name: GOOSE_DBSTRING
              valueFrom:
                secretKeyRef:
                  name: users-db-secret
                  key: DSN
```

### Running `down` in Kubernetes (Rollback `Job`)

If you ever need to roll back one migration step in Kubernetes, run a one-off pod/job overriding `args` to `["down"]`:

```bash
kubectl run users-db-migrate-down   --rm -i --restart=Never   --image=your-registry/users-migrations:latest   --env="GOOSE_DRIVER=postgres"   --env="GOOSE_DBSTRING=$DSN"   -- down
```

---

## Practical Tips for `down` Migrations

* **Always test `down` locally:** Before pushing a new migration, run `make migrate_up`, then `make migrate_down`, then `make migrate_up` again to verify your `-- +goose Down` SQL cleanly reverses your `-- +goose Up` SQL without dependency errors.
