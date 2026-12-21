---
weight: 40
---

## Configuration

EndpointElf reads flags first, then `ENDPOINTELF_CONFIG`, then `endpointelf.yaml`
or `endpointelf.yml` in the current directory.

```yaml
# Existing document to merge extracted routes into
baseDocument: existing.yaml

# Where to write the generated OpenAPI document
outputPath: api.yaml

# Which detector to run: auto (default), stdlib, gorilla, gin, chi, or httprouter
engine: auto

# OpenAPI version to emit: 3.0.3 (default) or 3.1.1; aliases 3.0 and 3.1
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

### License

```yaml
license:
  key: <string>
  filepath: <string>
```

License files can also be provided via `ENDPOINTELF_LICENSE_KEY` or
`ENDPOINTELF_LICENSE_FILE`.
