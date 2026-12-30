---
title: Introduction
type: docs
seoTitle: Generate OpenAPI Specs from Go Code
description: Generate OpenAPI 3.0 or 3.1 specs directly from Go code. Analyze net/http, gorilla/mux, Gin, chi and httprouter routes locally with AST parsing.
---

# EndpointElf

{{< columns >}}
## What is EndpointElf?

EndpointElf is a CLI tool that extracts HTTP routes from your Go codebase and generates an accurate OpenAPI document,
keeping your docs in sync with your implementation.

EndpointElf **does not require additional configuration** to extract routes. We believe that source code is the source
of truth for what software does and docs are an artifact of source code, so when the code changes the docs should follow.

EndpointElf analyzes source code locally on your machine with AST parsing and type information (`go/packages`, `go/types`). Dependency resolution may use the network (the Go toolchain can download modules that are missing from the module cache). No source code leaves your machine. Opt-in AI handoffs are planned but not available today.

<--->

## Why Use EndpointElf?

EndpointElf automates the manual updates to OpenAPI docs when routes are changed or added. EndpointElf removes error-prone
and time-consuming documentation updates so your docs match the code. Other solutions require you update docs in order to
update the code, but that isn't how software is maintained or the simplest way.

If your code uses [`gorilla/mux`](https://github.com/gorilla/mux), standard library [`net/http`](https://pkg.go.dev/net/http#hdr-Servers),
[`ServeMux`](https://pkg.go.dev/net/http#ServeMux), [`gin`](https://github.com/gin-gonic/gin), [`chi`](https://github.com/go-chi/chi), or [`httprouter`](https://github.com/julienschmidt/httprouter) write
your software as you would - using whatever patterns and designs you prefer. EndpointElf extracts HTTP routes
defined in those styles and builds an OpenAPI document describing the system.

{{< /columns >}}

## Features

- **Auto Route Detection**: Detect HTTP routes in your Go code.
- **Conditional Responses**: All possible responses statuses, types, headers, etc of an endpoint documented.
- **CI/CD Ready**: Seamlessly integrate into your pipeline.
- **Time-Saving**: Focus on development, not docs.
- **OpenAPI 3.0 and 3.1**: Generate precise OpenAPI 3.0.3 documents by default, with optional OpenAPI 3.1.1 output.

## How It Works

- **Run**: Point EndpointElf at your Go code.
- **Analyze**: It detects HTTP routes.
- **Generate**: Get an OpenAPI doc that reflects your implementation.

```shell
endpointelf update -o api.yaml ./code/
```

Get started with the [install guide](/docs/introduction/install/), a [gorilla/mux example](/docs/introduction/example/), and the [CLI reference](/docs/usage/cli/). See the [documentation](/docs/) for configuration, troubleshooting, and release notes.
