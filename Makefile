# REST_API_WITH_PAGINATION=restApiWithPaginationApp

# ## up: starts all containers in the background without forcing build
# up:
# 	@echo "Starting Docker images..."
# 	docker compose up -d
# 	@echo "Docker images started!"

# ## up_build: stops docker-compose (if running), builds all projects and starts docker compose
# up_build: build_restapiwithpagination
# 	@echo "Stopping docker images (if running...)"
# 	docker compose down
# 	@echo "Building (when required) and starting docker images..."
# 	docker compose up --build -d
# 	@echo "Docker images built and started!"

# ## down: stop docker compose
# down:
# 	@echo "Stopping docker compose..."
# 	docker compose down
# 	@echo "Done!"

# ## build_broker: builds the restApiWithPagination binary as a linux executable
# build_restapiwithpagination:
# 	@echo "Building restApiWithPagination binary..."
# # 	cd cmd/api/ && env GOOS=linux CGO_ENABLED=0 go build -o ${REST_API_WITH_PAGINATION} .
# 	cd RestApiWithPaginationV2/cmd/api && CGO_ENABLED=0 go build -o ../../bin/restapiwithpagination .
# 	@echo "Done!"

# ## test_db_init: creates the isolated users_test database and loads schema (one-time)
# test_db_init:
# 	docker exec -i $$(docker ps -qf "ancestor=postgres:14.5") psql -U postgres -c "CREATE DATABASE users_test;"
# 	docker exec -i $$(docker ps -qf "ancestor=postgres:14.5") psql -U postgres -d users_test < RestApiWithPaginationV2/DatabaseQuery.sql

# ## test: runs all unit + integration tests and prints total statement coverage
# test:
# 	cd RestApiWithPaginationV2 && \
# 	TEST_DSN="postgres://postgres:postgres@localhost:5432/users_test?sslmode=disable" \
# 	go test -coverprofile=coverage.out ./internal/... && \
# 	go tool cover -func=coverage.out | tail -n 1

# ## test_db_init: creates the isolated users_test database and loads schema on local Postgres (one-time) - If you're not using docker.
# test_db_init:
# 	PGPASSWORD=postgres psql -U postgres -h localhost -c "CREATE DATABASE users_test;"
# 	PGPASSWORD=postgres psql -U postgres -h localhost -d users_test -f RestApiWithPaginationV2/DatabaseQuery.sql

.PHONY: up up_build down build_restapiwithpagination test_db_init docker_test_db_init test test_unit race

REST_API_WITH_PAGINATION=restApiWithPaginationApp
TEST_DSN=postgres://postgres:postgres@localhost:5432/users_test?sslmode=disable

## up: starts all containers in the background without forcing build
up:
	@echo "Starting Docker images..."
	docker compose up -d
	@echo "Docker images started!"

## up_build: stops docker-compose (if running), builds all projects and starts docker compose
up_build: build_restapiwithpagination
	@echo "Stopping docker images (if running...)"
	docker compose down
	@echo "Building (when required) and starting docker images..."
	docker compose up --build -d
	@echo "Docker images built and started!"

## down: stop docker compose
down:
	@echo "Stopping docker compose..."
	docker compose down
	@echo "Done!"

## build_restapiwithpagination: builds the restApiWithPagination binary as a linux executable
build_restapiwithpagination:
	@echo "Building restApiWithPagination binary..."
	cd cmd/api && CGO_ENABLED=0 go build -o ../../bin/restapiwithpagination .
	@echo "Done!"

## test_db_init: creates the isolated users_test database and loads schema on local Postgres (one-time)
test_db_init:
	PGPASSWORD=postgres psql -U postgres -h localhost -c "CREATE DATABASE users_test;"
	PGPASSWORD=postgres psql -U postgres -h localhost -d users_test -f DatabaseQuery.sql

## docker_test_db_init: creates users_test and loads schema inside Docker Postgres (one-time)
docker_test_db_init:
	docker exec -i $$(docker ps -qf "ancestor=postgres:14.5") psql -U postgres -c "CREATE DATABASE users_test;"
	docker exec -i $$(docker ps -qf "ancestor=postgres:14.5") psql -U postgres -d users_test < DatabaseQuery.sql

## test_unit: runs fast unit tests without requiring PostgreSQL
test_unit:
	go test -cover ./internal/...

## test: runs all unit + integration tests and prints total statement coverage
test:
	TEST_DSN="$(TEST_DSN)" go test -count=1 -coverprofile=coverage.out ./internal/... && \
	go tool cover -func=coverage.out | tail -n 1 && \
	rm -f coverage.out

# # This command will always cache the result:
# 	TEST_DSN="$(TEST_DSN)" go test -coverprofile=coverage.out ./internal/... && \
# 	go tool cover -func=coverage.out | tail -n 1 && \
# 	rm -f coverage.out
# # If you want to run all the tests each time without any cache then use -count=1 flag
# 	TEST_DSN="$(TEST_DSN)" go test -count=1 -coverprofile=coverage.out ./internal/... && \
# 	go tool cover -func=coverage.out | tail -n 1 && \
# 	rm -f coverage.out


## race: TokenCleaner goroutine is already covered and tested in token_cleaner_test.go, and you can verify there are zero race conditions by running Go's race detector (-race).
race:
	TEST_DSN="$(TEST_DSN)" go test -race -count=1 ./internal/...
