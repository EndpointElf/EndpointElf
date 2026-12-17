---
weight: 20
---

## Bring Your Own Model

### ollama

Running models locally with ollama is supported. Using ollama as a local model manager and runner is supported
and after [downloading and installing ollama](https://www.ollama.com/download) EndpointElf can use the local models.

Run a model locally,

{{< tabs "run-ollama-model" >}}

{{< tab "qwen2.5" >}}
```
ollama run qwen2.5
```

Ollama [documentation on qwen2.5](https://ollama.com/library/qwen2.5)

{{< /tab >}}

{{< tab "codellama" >}}
```
ollama run codellama
```

Ollama [documentation on codellama](https://ollama.com/library/codellama)
{{< /tab >}}

{{< /tabs >}}

{{< hint info >}}
**Hint**:
Take advantage of [performance improvements](https://anakin.ai/blog/how-to-make-ollama-faster/) that ollama supports and their [FAQ](https://github.com/ollama/ollama/blob/main/docs/faq.md).
{{< /hint >}}

## Running EndpointElf

With your model running include it in EndpointElf's configuration. If you want to only extract routes with AI add `-ai=false` to the command.

```
endpointelf -ai.engine ollama -output api.yaml update ./code/
```

> Include `-ai.url=http://127.0.0.1:11434` to override the where EndpointElf communicates with an AI agent.
