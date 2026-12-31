---
weight: 80
seoTitle: Release Notes
description: Review EndpointElf release notes, including support for Gin, chi and httprouter, OpenAPI 3.1.1 output, TypeSpec output and merge improvements.
---

# Release Notes

## Unreleased

ADDITIONS

- TypeSpec (`.tsp`) output via `--format typespec`, `--output.format typespec`, `outputFormat: typespec`, or a `.tsp` output path. Default output remains OpenAPI.
- License verification accepts a comma-separated list of Ed25519 public keys so signing keys can rotate without breaking issued tokens. Tokens may include a payload `kid`.
- Offline AST extraction for net/http and gorilla/mux, plus Gin (#19), chi (#23), and httprouter (#24).
- Manual catch-all handler dispatch and per-method attribution (#18).
- OpenAPI 3.1.1 output (#6).
- Preserving components and path parameters when merging (#38).
- go-kit response types (#41).
- Wrapper helper routes (#54).

## Earlier pre-rewrite builds

Earlier pre-rewrite beta builds (v0.3.x) existed before the project was re-imported under GNU GPL v3 on 2026-12-18. Those builds are not the current CLI. The current CLI analyzes source locally on your machine with AST parsing; dependency resolution may use the network (the Go toolchain can download modules that are missing from the module cache). Development of the offline AST CLI resumed 2026-12-18.

We are actively developing EndpointElf. If you'd like to help test, reach out to [`support@endpointelf.com`](mailto:support@endpointelf.com).
