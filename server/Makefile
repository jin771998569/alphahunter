# alphahunter Go server — dev targets
# 用法：`make <target>`

GO         := go
BIN_DIR    := bin
BIN_NAME   := alphahunter
PKG        := ./...

.PHONY: help tidy build run test lint fmt clean

help:  ## show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

tidy:  ## go mod tidy
	$(GO) mod tidy

build:  ## compile to ./bin/alphahunter
	mkdir -p $(BIN_DIR)
	$(GO) build -o $(BIN_DIR)/$(BIN_NAME) .

run:  ## run server in foreground
	$(GO) run .

test:  ## run unit tests
	$(GO) test -v $(PKG)

lint:  ## go vet
	$(GO) vet $(PKG)

fmt:  ## gofmt -w
	$(GO) fmt $(PKG)

clean:  ## remove build artifacts
	rm -rf $(BIN_DIR)