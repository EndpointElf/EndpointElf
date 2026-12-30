---
weight: 10
seoTitle: Local Analysis of Go Source Code
description: Learn how EndpointElf analyzes Go source locally with go/packages and go/types, and when the Go toolchain may download missing modules.
---

# Code Privacy

EndpointElf is currently AST-only. Analysis runs locally on your machine with `go/packages` and `go/types`, and no source code is sent anywhere. Dependency resolution may use the network (the Go toolchain can download modules that are missing from the module cache).

Opt-in AI handoffs are planned ([issue #8](https://github.com/EndpointElf/EndpointElf/issues/8) and [issue #9](https://github.com/EndpointElf/EndpointElf/issues/9)) and are not part of the current CLI.

See the [install guide](/docs/introduction/install/) to run the CLI locally. Reach out to [`support@endpointelf.com`](mailto:support@endpointelf.com) if you have more questions.
