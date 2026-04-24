.PHONY: build run scan search migrate clean

BINARY_NAME=media-db

build:
	go build -o $(BINARY_NAME) ./cmd/media-db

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
	rm -f *.db-journal *.db-wal
