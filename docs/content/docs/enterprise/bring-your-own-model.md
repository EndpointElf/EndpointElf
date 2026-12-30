---
weight: 20
seoTitle: Bring Your Own Model
description: EndpointElf analyzes Go source locally with go/packages and go/types. The Go toolchain may download, over the network, modules that are missing from the module cache.
---

# Bring Your Own Model

{{< hint info >}}
Bring-your-own-model / AI handoffs are planned and not available yet. EndpointElf currently analyzes source locally on your machine with AST parsing; dependency resolution may use the network (the Go toolchain can download modules that are missing from the module cache). Track [issue #8](https://github.com/EndpointElf/EndpointElf/issues/8) and [issue #9](https://github.com/EndpointElf/EndpointElf/issues/9).
{{< /hint >}}

The planned work is opt-in handoffs that send only the code that matters, with an audit trail of what was sent. Local runners such as Ollama are a possible future option.

The current CLI extracts routes locally:

```
endpointelf update -o api.yaml ./code/
```
