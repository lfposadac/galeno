# Atajos de desarrollo. Ver docs/development.md.
TEST_DATABASE_URL ?= postgres://galeno:galeno@localhost:5432/galeno_test?sslmode=disable

.PHONY: db api test lint security

db:      ## PostgreSQL local en docker
	docker compose up -d db

api:     ## API en :8080 contra la base local
	go run ./cmd/galeno

test:    ## pruebas, incluidas las de integración contra PostgreSQL real
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -race -count=1 ./...

lint:    ## formato y análisis estático
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...

security: ## SAST y vulnerabilidades conocidas
	go run github.com/securego/gosec/v2/cmd/gosec@v2.31.0 -quiet ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
