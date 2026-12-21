---
weight: 10
---

## Command Line Tool

EndpointElf inspects Go source with `go/packages` and writes an OpenAPI 3 document.
No AI model is used.

```
endpointelf update [options] <source-dir> [source-dir...]
```

If no source directory is given, the current directory is used.

### Flags

| Flag | Description |
| --- | --- |
| `-o, --output` | Output file. Default: `openapi.yaml` |
| `-b, --base` | Existing OpenAPI file to merge into |
| `-c, --config` | Path to `endpointelf.yaml` |
| `--engine` | `auto` (default), `stdlib`, `gorilla`, `gin`, `chi`, or `httprouter` |
| `-v, --verbose` | Verbose logging |

If `--base` is omitted and the output file already exists, that file is used as
the base so hand-edited `info`, summaries, descriptions, and tags survive a
second run.

### Examples

```
endpointelf update ./cmd/api
endpointelf update -o docs/api.yaml --engine gorilla ./pkg/server
endpointelf update --base docs/api.yaml --output docs/api.yaml .
```
