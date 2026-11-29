.PHONY: build test vet fmt run scan search duplicates migrate clean

BINARY_NAME=picasa2xmp

build:
	go build -o $(BINARY_NAME) ./cmd/picasa2xmp

test:
	go test -v ./...

vet:
	go vet ./...

fmt:
	gofmt -w ./cmd ./internal

run: build
	./$(BINARY_NAME)

scan: build
	./$(BINARY_NAME) scan . --detect-remove

search: build
	./$(BINARY_NAME) search

duplicates: build
	./$(BINARY_NAME) duplicates

migrate:
	go run ./cmd/migrate/main.go

clean:
	rm -f $(BINARY_NAME)
	rm -f *.db-journal *.db-wal *.db-shm
