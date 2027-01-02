---
weight: 10
title: CLI
seoTitle: Go OpenAPI CLI Commands and Flags
description: Use the EndpointElf CLI to generate OpenAPI or TypeSpec files, merge into an existing spec, choose a router, and include or exclude routes.
---

# Command Line Tool

EndpointElf inspects Go source with `go/packages` and writes an OpenAPI 3 document.
No AI model is used. Install the CLI with [`go install`](/docs/introduction/install/), then point it at your Go module. Route filters, output format, and engine selection can also be set in [`endpointelf.yaml`](/docs/usage/configuration/).

```
endpointelf [global options] command [command options]
endpointelf update [options] <source-dir> [source-dir...]
```

If no source directory is given, the current directory is used.

## Global flags

| Flag | Description |
| --- | --- |
| `--verbose` | Verbose logging. Place this flag before the command. There is no `-v` alias because `-v` is `--version`. |
| `--version`, `-v` | Print the version |
| `--help`, `-h` | Show help |

Example: `endpointelf --verbose update ./cmd/api`

## Flags

Update flags belong after `update`. Flags placed before `update` (for example `endpointelf -output api.yaml update`) fail with `flag provided but not defined`.

| Flag | Description |
| --- | --- |
| `-o, --output` | Output file. Default: `openapi.yaml`, or `main.tsp` when the format is TypeSpec |
| `-b, --base` | Existing OpenAPI document to merge into (preserves summary, description, tags, info) |
| `-c, --config` | Path to an EndpointElf config file (`endpointelf.yaml`) |
| `--engine` | Route detector: `auto` (default), `stdlib`, `gorilla`, `gin`, `chi`, or `httprouter` |
| `--format`, `--output.format` | Output format: `openapi` (default) or `typespec` |
| `--openapi-version` | OpenAPI version to emit: `3.0.3` (default) or `3.1.1`; aliases `3.0` and `3.1`. Cannot be combined with TypeSpec output |
| `--include-route` | Keep only routes matching `PATH` or `METHOD PATH` (repeatable). Overrides config `includeRoutes` when set |
| `--exclude-route` | Drop routes matching `PATH` or `METHOD PATH` (repeatable). Overrides config `excludeRoutes` when set. Exclude wins over include |
| `--license-key` | Offline license key (overrides config `license.key`; `ENDPOINTELF_LICENSE_KEY` is also honored) |

If `--base` is omitted and the output file already exists, that file is used as
the base so hand-edited `info`, summaries, descriptions, and tags survive a
second run. The base must be OpenAPI 3. A Swagger 2.0 base is rejected; convert
it first (for example with swagger2openapi).

Flags override the config file. `--openapi-version` is applied before extraction;
an unsupported value (for example `2.0` or `3.1.0`) fails and does not overwrite
the output file. `--include-route` and `--exclude-route` are also validated
before extraction; an invalid pattern fails and does not overwrite the output
file.

Route filters run after extraction and before the operation limit. Dropped
routes do not count toward the free-tier cap. Pattern syntax is the same as
config `includeRoutes` / `excludeRoutes`: `*` is one path segment, `**` crosses
segments, trailing `/**` also matches the prefix path, `{param}` is a literal
template segment, and a method prefix is optional and case-insensitive. Exclude
wins over include. TypeSpec output uses the same filtered operations.

The default is OpenAPI 3.0.3. To migrate a spec to 3.1.1, run
`endpointelf update --openapi-version 3.1.1`. Re-running `update` without the
flag on a 3.1 document keeps 3.1.1.

To emit TypeSpec, pass `--format typespec` (or `--output.format typespec`). When
no format is set and the output path ends in `.tsp`, TypeSpec is selected
automatically. TypeSpec output defaults to `main.tsp` when no `-o` is given.
`--openapi-version` cannot be combined with TypeSpec output. Existing `.tsp`
files are not loaded as an OpenAPI base; pass `--base` with an OpenAPI file if
you want to merge.

The generated TypeSpec uses `@typespec/http`. After installing
`@typespec/compiler` and `@typespec/http`, compile with `tsp compile main.tsp`.

## Examples

```
endpointelf update ./cmd/api
endpointelf --verbose update ./cmd/api
endpointelf update -o docs/api.yaml --engine gorilla ./pkg/server
endpointelf update --base docs/api.yaml --output docs/api.yaml .
endpointelf update --openapi-version 3.1.1 ./cmd/api
endpointelf update --format typespec ./cmd/api
endpointelf update -o api.tsp ./cmd/api
endpointelf update --base openapi.yaml -o public-api.yaml --include-route '/api/inventory/**' --exclude-route 'POST /debug' ./cmd/api
endpointelf update --base docs/api.yaml -o docs/api.public.yaml --exclude-route '/internal/**' ./cmd/api
```

When using route filters, keep the unfiltered base file separate from the
filtered output. Pass `--base` with a distinct `-o` path. If `openapi.yaml`
or `-o` already exists and `--base` is omitted, `update` loads that file as
the implicit base and overwrites it, permanently dropping hand-edited
base-only operations outside the filter.
