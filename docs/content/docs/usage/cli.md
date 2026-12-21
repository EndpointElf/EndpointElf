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
| `--openapi-version` | OpenAPI version to emit: `3.0.3` (default) or `3.1.1`; aliases `3.0` and `3.1` |
| `-v, --verbose` | Verbose logging |

If `--base` is omitted and the output file already exists, that file is used as
the base so hand-edited `info`, summaries, descriptions, and tags survive a
second run.

Flags override the config file. `--openapi-version` is applied before extraction;
an unsupported value (for example `2.0` or `3.1.0`) fails and does not overwrite
the output file.

The default is OpenAPI 3.0.3. To migrate a spec to 3.1.1, run
`endpointelf update --openapi-version 3.1.1`. Re-running `update` without the
flag on a 3.1 document keeps 3.1.1.

### Examples

```
endpointelf update ./cmd/api
endpointelf update -o docs/api.yaml --engine gorilla ./pkg/server
endpointelf update --base docs/api.yaml --output docs/api.yaml .
endpointelf update --openapi-version 3.1.1 ./cmd/api
```
