---
weight: 40
---

## Configuration

The config file is chosen from the `ENDPOINTELF_CONFIG` environment variable if it is set; otherwise from `-c`/`--config`; otherwise EndpointElf looks for `endpointelf.yaml` and then `endpointelf.yml` in the current directory. `ENDPOINTELF_CONFIG` therefore takes precedence over `-c`/`--config`. Values set by command-line flags override the corresponding values in the loaded config file.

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

### License

```yaml
license:
  key: <string>
  filepath: <string>
```

License files can also be provided via `ENDPOINTELF_LICENSE_KEY` or
`ENDPOINTELF_LICENSE_FILE`.
