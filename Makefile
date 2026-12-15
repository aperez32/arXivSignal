# Lambda binaries: static, linux/arm64, named `bootstrap` for the provided.al2023 runtime.
LAMBDAS ?=                       # e.g. daily api mcp (added as each command lands)
LAMBDA_ENV := CGO_ENABLED=0 GOOS=linux GOARCH=arm64
LAMBDA_FLAGS := -trimpath -tags lambda.norpc -ldflags="-s -w"

.PHONY: test vet build lambdas check-linux clean

test:
	go test ./...

vet:
	go vet ./...

build:
	go build -o bin/asig ./cmd/asig

# build/lambda/<name>.zip for every name in LAMBDAS
lambdas: $(addprefix build/lambda/,$(addsuffix .zip,$(LAMBDAS)))

build/lambda/%.zip: FORCE
	@mkdir -p build/lambda/$*
	$(LAMBDA_ENV) go build $(LAMBDA_FLAGS) -o build/lambda/$*/bootstrap ./cmd/$*
	cp config.toml build/lambda/$*/config.toml
	cd build/lambda/$* && rm -f ../$*.zip && zip -qX ../$*.zip bootstrap config.toml
	@echo "built $@ ($$(du -h $@ | cut -f1))"

# Proves every command cross-compiles for Lambda without cgo.
check-linux:
	$(LAMBDA_ENV) go build $(LAMBDA_FLAGS) -o /dev/null ./...

clean:
	rm -rf bin build

FORCE:
