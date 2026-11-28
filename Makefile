.PHONY: db db-down test lint run build

db:
	docker compose up -d --wait

db-down:
	docker compose down

test:
	go test ./...

lint:
	gofmt -l .
	go vet ./...
	golangci-lint run ./...

run: db
	go run .

build:
	go build -o tornsuggest .
