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

.PHONY: examples
examples:
	go run ./cmd/endpointelf -debug -o ./docs/examples/gorilla/basic/api.yaml update ./docs/examples/gorilla/basic/

.PHONY: clean
clean:
	@rm -rf ./bin/ ./dist/ ./tmp/ coverage.txt misspell* staticcheck lint-project.sh

# ENDPOINTELF_LICENSE_PUBLIC_KEY is one or more standard-base64 Ed25519
# public keys. Separate keys with commas and no spaces (go -ldflags -X values
# cannot contain spaces). Example: KEY1,KEY2
LICENSE_PUBLIC_KEY_LDFLAGS :=
ifneq ($(ENDPOINTELF_LICENSE_PUBLIC_KEY),)
LICENSE_PUBLIC_KEY_LDFLAGS := -X github.com/EndpointElf/EndpointElf/internal/license.DefaultPublicKeyBase64=$(ENDPOINTELF_LICENSE_PUBLIC_KEY)
endif

.PHONY: require-license-public-key
require-license-public-key:
	@stripped=$$(printf '%s' "$$ENDPOINTELF_LICENSE_PUBLIC_KEY" | tr -d '[:space:],'); \
	if [ -z "$$stripped" ]; then echo "ERROR: ENDPOINTELF_LICENSE_PUBLIC_KEY is unset or empty; refusing to build without a verifying public key." >&2; exit 1; fi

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
