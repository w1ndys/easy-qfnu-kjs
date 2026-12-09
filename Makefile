.PHONY: check test integration build dev-db
check:
	cd backend && go test ./... && go vet ./... && go build ./...
test:
	cd backend && go test -race ./...
integration:
	@test -n "$$TEST_DATABASE_URL" || (echo 'TEST_DATABASE_URL required'; exit 1)
	cd backend && go test -race -count=1 ./internal/syncer
build:
	cd backend && go build -o bin/kjs ./cmd/kjs
dev-db:
	docker compose -f deploy/compose.dev.yaml up -d
