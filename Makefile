.PHONY: build build-linux deploy run test test-race test-one fmt vet tidy clean

# Service to run: make run SVC=nearbyfriends ARGS="-ttl=5m"
SVC ?= proximity

# Target arch for build-linux: make build-linux GOARCH=arm64
GOARCH ?= amd64

build: ## Build every service in cmd/ into bin/
	@for dir in cmd/*/; do \
		svc=$$(basename $$dir); \
		echo "building bin/$$svc"; \
		go build -o bin/$$svc ./cmd/$$svc || exit 1; \
	done

build-linux: ## Cross-compile every service for Linux into bin/linux_$(GOARCH)/
	@for dir in cmd/*/; do \
		svc=$$(basename $$dir); \
		echo "building bin/linux_$(GOARCH)/$$svc"; \
		GOOS=linux GOARCH=$(GOARCH) CGO_ENABLED=0 \
			go build -trimpath -ldflags="-s -w" -o bin/linux_$(GOARCH)/$$svc ./cmd/$$svc || exit 1; \
	done

deploy: ## Build and deploy both services to the VPS (see deploy/config.env)
	./deploy/deploy.sh

run: ## Run one service (choose with SVC=, flags via ARGS=)
	go run ./cmd/$(SVC) $(ARGS)

test: ## Run all tests
	go test ./...

test-race: ## Run all tests with the race detector
	go test -race ./...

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
