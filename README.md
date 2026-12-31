# EndpointElf

Generate OpenAPI documents from Go HTTP source — the opposite of code-from-spec tools.

Documentation: [endpointelf.com](https://endpointelf.com).
Go package: [pkg.go.dev/github.com/EndpointElf/EndpointElf](https://pkg.go.dev/github.com/EndpointElf/EndpointElf).

EndpointElf type-checks your module with `go/packages` and walks the AST with type
information. It does **not** send source to an AI model.

Supported today:

- Go `net/http` (`http.Handle`, `http.HandleFunc`, `http.ServeMux`, including Go 1.22+ method+path patterns)
- [gorilla/mux](https://github.com/gorilla/mux) (chained `Methods`/`Path`/`Headers`/`Queries`, subrouters, method values)
- [gin](https://github.com/gin-gonic/gin) (`gin.Engine` / `gin.RouterGroup`, groups, bindings, `*gin.Context` handlers)
- [go-chi/chi](https://github.com/go-chi/chi) (`chi.NewRouter` / `chi.Mux`, `Route`/`Group`/`Mount`, `{param}` and `{param:regex}`)
- [julienschmidt/httprouter](https://github.com/julienschmidt/httprouter) (`httprouter.New` / `*httprouter.Router`, `GET`/`POST`/`Handle`/`Handler`/`HandlerFunc`/`ServeFiles`, `:name` and `*filepath`)

## Install

```
go install github.com/EndpointElf/EndpointElf/cmd/endpointelf@latest
```

`go install` is the recommended method. Pre-built binaries for Linux, macOS, and
Windows (amd64 and arm64) are published on
[GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases) when a
version is tagged.

## Usage

```
endpointelf update ./cmd/api
endpointelf update -o api.yaml -engine gorilla ./pkg/server
endpointelf update --base existing.yaml --output api.yaml .
endpointelf update --openapi-version 3.1.1 ./cmd/api
endpointelf update --format typespec ./cmd/api
endpointelf update -o api.tsp ./cmd/api
endpointelf update --base openapi.yaml -o public-api.yaml --include-route '/api/inventory/**' --exclude-route 'POST /debug' ./cmd/api
```

`update` writes `openapi.yaml` in the current directory unless `-o`/`outputPath` is set.
If the output file already exists it is used as the base document so hand-edited
`info`, `summary`, `description`, and `tags` are kept.

When filtering routes, keep the unfiltered base file separate from the filtered
output. Create that base first with `endpointelf update -o openapi.yaml ./cmd/api`,
or pass an existing unfiltered document as `--base`; the base file must exist
before the filtered command.

If the base and filtered output are the same file, filtered-out hand-edited operations are
lost: if `-o` already exists and `--base` is omitted, `update` loads that file
as the implicit base and overwrites it.

Output is OpenAPI 3.0.3 by default. Pass `--openapi-version 3.1.1` (or `3.1`) to emit
OpenAPI 3.1.1. Re-running `update` on a 3.1 document keeps 3.1.1 unless you explicitly
select 3.0.3.

To emit TypeSpec instead of OpenAPI, pass `--format typespec` (or `--output.format typespec`,
or `outputFormat: typespec` in the config). When no format is set and `-o` ends in `.tsp`,
TypeSpec is selected automatically. TypeSpec's default output path is `main.tsp`.
`--openapi-version` applies only to OpenAPI output and cannot be combined with TypeSpec.
The generated file uses `@typespec/http`; compile it with `tsp compile main.tsp` after
installing `@typespec/compiler` and `@typespec/http`.

### Config file

`endpointelf.yaml` (or `ENDPOINTELF_CONFIG`):

```yaml
baseDocument: existing.yaml
outputPath: api.yaml
engine: auto   # auto | stdlib | gorilla | gin | chi | httprouter
openapiVersion: 3.0.3  # 3.0.3 (default) or 3.1.1; aliases 3.0 and 3.1
outputFormat: openapi  # openapi (default) or typespec

# Directories to skip, relative to the analyzed path (prefixes or globs).
excludePaths: []
# Directories to keep even if default skip rules would omit them
# (e2e/, test/, tests/, testing/, testutil/, examples/, ...).
includePaths: []

# Keep only matching operations (PATH or "METHOD PATH"). Empty means no include filter.
includeRoutes: []
# Drop matching operations. Exclude wins over include. Applied before the operation cap.
excludeRoutes: []
```

Route filters match URL paths (and optional HTTP methods) after extraction and
before the free-tier operation limit. `*` matches within one path segment, `**`
matches across segments, and a trailing `/**` also matches the prefix path itself
(`/api/inventory/**` keeps `/api/inventory`). Path parameters like `{id}` are
literal template segments. CLI `--include-route` / `--exclude-route` override the
corresponding config lists when set.

## How it works

1. Load the requested packages with `golang.org/x/tools/go/packages` (full type info).
2. Find route registrations (`http.HandleFunc`, `mux.NewRouter().Path(...).HandlerFunc`, …).
3. Resolve the handler (func literal, named func, method value, factory, `ServeHTTP`).
4. Inspect the handler body for status codes, headers, path/query/header params, and JSON bodies.
5. Emit OpenAPI 3.0.3 (or 3.1.1 when `openapiVersion` / `--openapi-version` is set) and merge with any existing document.

Tree-sitter is not used. For Go, `go/types` is what makes handler resolution and
cross-file mux wiring reliable.

## Develop

```
go test ./...
go run ./cmd/endpointelf update -o /tmp/api.yaml ./pkg/extract/testdata/gorilla/multifile
```

Release builds embed one or more license verifying public keys with
`ENDPOINTELF_LICENSE_PUBLIC_KEY`. Separate keys with commas and no spaces
(`go -ldflags` `-X` values cannot contain spaces), for example `KEY1,KEY2`.
Each entry may be standard or URL base64, padded or raw.
`make require-license-public-key` fails if the variable is unset, empty, contains
whitespace, has empty list entries, or contains an entry that is not a 32-byte
Ed25519 public key.

End-to-end golden files live under `pkg/openapi/testdata/e2e/`. Normal
`go test ./...` fails with a diff when generated OpenAPI drifts. After an
intentional extractor or generator change, rewrite the golden specs with:

```
go test ./... -update
```

## License

EndpointElf is licensed under the [GNU General Public License v3.0](LICENSE).
