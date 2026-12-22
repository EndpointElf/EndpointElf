---
weight: 20
---

## Bring Your Own Model

{{< hint info >}}
Bring-your-own-model / AI handoffs are planned and not available yet. EndpointElf is currently 100% offline and AST-only. Track [issue #8](https://github.com/EndpointElf/EndpointElf/issues/8) and [issue #9](https://github.com/EndpointElf/EndpointElf/issues/9).
{{< /hint >}}

The planned work is opt-in handoffs that send only the code that matters, with an audit trail of what was sent. Local runners such as Ollama are a possible future option.

The current CLI extracts routes offline:

```
endpointelf update -o api.yaml ./code/
```
