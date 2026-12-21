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

# Directories to skip, relative to the analyzed path (prefixes or globs)
excludePaths: []

# Directories to keep even if default skip rules would omit them
# (e2e, test, tests, testing, testutil, testutils, testhelper,
# testhelpers, examples, example)
includePaths: []
```

Older `ai`, `useAI`, `useAST`, and `ast.engine` keys are ignored (or mapped:
`ast.engine` is treated as `engine`) so existing config files still parse.

### License

```yaml
license:
  key: <string>
  filepath: <string>
```

License files can also be provided via `ENDPOINTELF_LICENSE_KEY` or
`ENDPOINTELF_LICENSE_FILE`.
