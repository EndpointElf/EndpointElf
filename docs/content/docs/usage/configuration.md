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

# Which detector to run: auto (default), stdlib, gorilla, or gin
engine: auto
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
