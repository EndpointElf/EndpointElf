---
weight: 40
seoTitle: Go OpenAPI Generation Configuration
description: "Configure EndpointElf with endpointelf.yaml: set output files, OpenAPI version, router detection, skipped directories and route filters."
---

# Configuration

The config file is chosen from the `ENDPOINTELF_CONFIG` environment variable if it is set; otherwise from `-c`/`--config`; otherwise EndpointElf looks for `endpointelf.yaml` and then `endpointelf.yml` in the current directory. `ENDPOINTELF_CONFIG` therefore takes precedence over `-c`/`--config`. Values set by command-line flags override the corresponding values in the loaded config file. See the [CLI reference](/docs/usage/cli/) for the flag names.

```yaml
# Existing document to merge extracted routes into
baseDocument: existing.yaml

# Where to write the generated document
outputPath: api.yaml

# Output format: openapi (default) or typespec
outputFormat: openapi

# Which detector to run: auto (default), stdlib, gorilla, gin, chi, or httprouter
engine: auto

# OpenAPI version to emit: 3.0.3 (default) or 3.1.1; aliases 3.0 and 3.1.
# Applies only to OpenAPI output; cannot be combined with outputFormat: typespec.
openapiVersion: 3.0.3

# Directories to skip, relative to the analyzed path (prefixes or globs)
excludePaths: []

# Directories to keep even if default skip rules would omit them
# (e2e, test, tests, testing, testutil, testutils, testhelper,
# testhelpers, examples, example)
includePaths: []

# Keep only matching operations (PATH or "METHOD PATH"). Empty means no include filter.
includeRoutes: []

# Drop matching operations. Exclude wins over include. Applied before the operation cap.
excludeRoutes: []
```

Older `ai`, `useAI`, `useAST`, and `ast.engine` keys are ignored (or mapped:
`ast.engine` is treated as `engine`) so existing config files still parse.

`openapiVersion` defaults to `3.0.3` when omitted. CLI `--openapi-version`
overrides this value. To migrate from 3.0.3 to 3.1.1, set `openapiVersion: 3.1.1`
(or pass the flag) and re-run `update`. Re-running without a version setting on
an existing 3.1 document keeps 3.1.1.

`outputFormat` defaults to `openapi`. Set `outputFormat: typespec` (or pass
`--format typespec` / `--output.format typespec`) to emit TypeSpec. CLI flags
override the config file. When no format is set and `outputPath` ends in `.tsp`,
TypeSpec is selected automatically. TypeSpec's default `outputPath` is `main.tsp`.
`--openapi-version` / `openapiVersion` cannot be combined with TypeSpec output.
The generated file uses `@typespec/http`; compile with `tsp compile main.tsp`
after installing `@typespec/compiler` and `@typespec/http`.

### Route filters

`includeRoutes` and `excludeRoutes` select operations by URL path (and optional
HTTP method) after extraction. Filtering runs before the operation limit, so
dropped routes do not count toward the free-tier cap. TypeSpec output uses the
same filtered document.

Each pattern is `PATH` (any method) or `METHOD PATH`. Method matching is
case-insensitive. Path matching:

- Exact literal segments by default, including `{id}`-style parameter templates
  (`/users/{id}` matches `/users/{id}` and does not match `/users/{vin}` or
  `/users/123`). `{` and `}` are not glob syntax.
- `*` matches zero or more characters in a single path segment (not `/`).
  `/api/inventory/*` matches `/api/inventory/items` and
  `/api/inventory/template.csv`, and does not match `/api/inventory` or
  `/api/inventory/items/{id}`. `/api/webhooks*` matches `/api/webhooks` and
  `/api/webhooks-v2`, and does not match `/api/webhooks/stripe`.
- `**` matches zero or more characters across segments (including `/`).
  `/api/webhooks**` matches `/api/webhooks`, `/api/webhooks/stripe`, and
  `/api/webhooks/{id}/deliveries`.
- Trailing `/**` also matches the prefix with zero extra segments:
  `/api/inventory/**` matches `/api/inventory`, `/api/inventory/`,
  `/api/inventory/items`, and `/api/inventory/items/{id}`. Middle `**` works
  the same way: `/api/**/items` matches `/api/items` and `/api/foo/bar/items`.
- Trailing slashes are literal unless a glob consumes them (`/guides` does not
  match `/guides/`; `/guides/**` matches both).

When `includeRoutes` is non-empty, only matching operations are kept. When
`excludeRoutes` is non-empty, matching operations are dropped. Exclude always
wins over include. When both lists are empty, no route filtering is applied.

CLI `--include-route` / `--exclude-route` override the corresponding config
lists when provided.

When filtering routes against an existing OpenAPI base, keep the authoritative
unfiltered base (`baseDocument`) separate from the filtered output
(`outputPath`) so hand-edited base-only operations are not overwritten by a
later run that reads the filtered file as the base.

### License

```yaml
license:
  key: <string>
  filepath: <string>
```

License files can also be provided via `ENDPOINTELF_LICENSE_KEY` or
`ENDPOINTELF_LICENSE_FILE`.
