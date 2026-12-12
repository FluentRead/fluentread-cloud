.PHONY: dev web-install web-dev web-typecheck web-build vet test test-race test-server build clean

dev:
	APP_ENV=dev go run ./cmd/server

web-install:
	cd web && npm ci

web-dev:
	cd web && npm run dev

web-typecheck:
	cd web && npm run typecheck

web-build:
	cd web && npm run typecheck && npm run build

vet:
	go vet ./...

test:
	APP_ENV=test go test -count=1 ./...

test-race:
	APP_ENV=test go test -race -count=1 ./...

test-server:
	APP_ENV=test HTTP_ADDR=127.0.0.1:8788 DB_DSN=./data/test.db MAILER_MODE=console go run ./cmd/server

build: web-build
	mkdir -p bin
	go build -o bin/fluentread-cloud ./cmd/server

clean:
	rm -rf bin web/dist/assets web/dist/index.html
