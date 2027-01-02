GIT_TAG := $(shell git tag --points-at HEAD)

# Detect the operating system
UNAME_S := $(shell uname -s)
UNAME_P := $(shell uname -p)

# Determine the platform
ifeq ($(UNAME_S),Linux)
    OS := linux
    ARCH := amd64
endif
ifeq ($(UNAME_S),Darwin)
    OS := darwin
    ifeq ($(UNAME_P),arm)
        ARCH := arm64
    else
        ARCH := amd64
    endif
endif
ifeq ($(OS),Windows_NT)
    OS := windows
    ARCH := amd64
endif

.PHONY: check
check:
ifeq ($(OS),windows)
	go test ./...
else
	@wget -O lint-project.sh https://raw.githubusercontent.com/moov-io/infra/master/go/lint-project.sh
	@chmod +x ./lint-project.sh
	COVER_THRESHOLD=25.0 ./lint-project.sh
endif

# Generate each example to a fresh path so the committed spec is not used as
# an implicit merge base, then replace api.yaml contents (keep dest mode).
# stdlib/merge writes merged.yaml from an explicit --base so the committed
# result is never reused as the next merge base.
.PHONY: examples
examples:
	@set -e; \
	tmp=$$(mktemp); \
	trap 'rm -f "$$tmp"' EXIT; \
	for spec in docs/examples/*/*/api.yaml; do \
		dir=$$(dirname $$spec); \
		rm -f $$tmp; \
		go run ./cmd/endpointelf update -o $$tmp $$dir/; \
		cat $$tmp > $$spec; \
	done; \
	rm -f $$tmp; \
	go run ./cmd/endpointelf update --base docs/examples/stdlib/merge/base.yaml -o $$tmp docs/examples/stdlib/merge/; \
	cat $$tmp > docs/examples/stdlib/merge/merged.yaml

.PHONY: clean
clean:
	@rm -rf ./bin/ ./dist/ ./tmp/ coverage.txt misspell* staticcheck lint-project.sh

# ENDPOINTELF_LICENSE_PUBLIC_KEY is one or more Ed25519 public keys (standard
# or URL base64, padded or raw). Separate keys with commas and no spaces
# (go -ldflags -X values cannot contain spaces). Example: KEY1,KEY2
# require-license-public-key rejects missing keys, whitespace, empty entries,
# and entries that are not 32-byte public keys.
LICENSE_PUBLIC_KEY_LDFLAGS :=
ifneq ($(ENDPOINTELF_LICENSE_PUBLIC_KEY),)
LICENSE_PUBLIC_KEY_LDFLAGS := -X github.com/EndpointElf/EndpointElf/internal/license.DefaultPublicKeyBase64=$(ENDPOINTELF_LICENSE_PUBLIC_KEY)
endif

.PHONY: require-license-public-key
require-license-public-key:
	@go run ./internal/license/require

.PHONY: dist
dist: clean
	go build -ldflags "-X github.com/EndpointElf/EndpointElf.GitTag=$(GIT_TAG) $(LICENSE_PUBLIC_KEY_LDFLAGS)" -o ./bin/endpointelf github.com/EndpointElf/EndpointElf/cmd/endpointelf
	zip ./bin/EndpointElf_$(OS)_$(ARCH)_$(TAG).zip ./bin/endpointelf
	rm -f ./bin/endpointelf

.PHONY: cover-test cover-web
cover-test:
	go test -coverprofile=cover.out ./...
cover-web:
	go tool cover -html=cover.out
