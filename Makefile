.PHONY: build run test test-one fmt vet tidy clean

BIN := bin/proximity
PKG := ./cmd/proximity

build: ## Compile the server binary into bin/
	go build -o $(BIN) $(PKG)

run: ## Run the server (override flags via ARGS, e.g. make run ARGS="-index=quadtree")
	go run $(PKG) $(ARGS)

test: ## Run all tests
	go test ./...

# Run a single test: make test-one PKG=./internal/geo RUN=TestEncode
test-one:
	go test $(PKG) -run $(RUN) -v

fmt: ## Format all Go source
	go fmt ./...

vet: ## Static analysis
	go vet ./...

tidy: ## Sync go.mod/go.sum
	go mod tidy

clean:
	rm -rf bin
