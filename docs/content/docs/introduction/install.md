---
weight: 20
---

## Install

### Install with Go

Requires a Go toolchain.

```
go install github.com/EndpointElf/EndpointElf/cmd/endpointelf@latest
```

The listed v0.3.7 archives are older pre-release builds of the previous CLI. `go install` builds the current CLI.

{{< tabs "install-endpointelf" >}}

{{< tab "MacOS" >}}
### Download

Download the [v0.3.7 archive](https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_darwin_arm64_v0.3.7.zip) and unzip.

This legacy archive does not support the `update -o` form used in "Running EndpointElf" below and in the CLI Reference. Install with `go install` (above) to follow those commands.

```
wget https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_darwin_arm64_v0.3.7.zip
```
```
unzip EndpointElf_darwin_arm64_v0.3.7.zip
```

{{< /tab >}}

{{< tab "MacOS (Intel)" >}}
### Download

Download the [v0.3.7 archive](https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_darwin_amd64_v0.3.7.zip) and unzip.

This legacy archive does not support the `update -o` form used in "Running EndpointElf" below and in the CLI Reference. Install with `go install` (above) to follow those commands.

```
wget https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_darwin_amd64_v0.3.7.zip
```
```
unzip EndpointElf_darwin_amd64_v0.3.7.zip
```

{{< /tab >}}

{{< tab "Linux" >}}
### Download

Download the [v0.3.7 archive](https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_linux_amd64_v0.3.7.zip) and unzip.

This legacy archive does not support the `update -o` form used in "Running EndpointElf" below and in the CLI Reference. Install with `go install` (above) to follow those commands.

```
wget https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_linux_amd64_v0.3.7.zip
```
```
unzip EndpointElf_linux_amd64_v0.3.7.zip
```

{{< /tab >}}

{{< tab "Windows" >}}
### Download

Download the [v0.3.7 archive](https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_windows_amd64_v0.3.7.zip) and unzip.

This legacy archive does not support the `update -o` form used in "Running EndpointElf" below and in the CLI Reference. Install with `go install` (above) to follow those commands.

```
wget https://endpointelf-releases.nyc3.cdn.digitaloceanspaces.com/dl/EndpointElf_windows_amd64_v0.3.7.zip
```
```
unzip EndpointElf_windows_amd64_v0.3.7.zip
```

{{< /tab >}}

{{< /tabs >}}


## Running EndpointElf

Once you have EndpointElf on your system you can generate an OpenAPI document from Go code.
Run EndpointElf on a directory with HTTP routes.

The example lives in the EndpointElf repository. Clone it so the path exists:

```
git clone https://github.com/EndpointElf/EndpointElf.git
cd EndpointElf
```

```
endpointelf update -o api.yaml ./docs/examples/gorilla/basic
```
```
time=2026-12-22T04:47:29.181-06:00 level=INFO msg="extracting HTTP routes from ./docs/examples/gorilla/basic (engine=auto)"
time=2026-12-22T04:47:29.345-06:00 level=INFO msg="wrote 1 operation(s) to api.yaml"
```

## CLI Reference

```
endpointelf --help
```
```
NAME:
   EndpointElf - Generate OpenAPI documents from Go HTTP source

USAGE:
   endpointelf [global options] command [command options]

VERSION:
   v0.0.0

DESCRIPTION:
   Walks Go source with go/packages and go/types (no AI) and writes an OpenAPI 3 spec for net/http, gorilla/mux, gin, chi, and httprouter routes.

AUTHOR:
   EndpointElf Team <support@endpointelf.com>

COMMANDS:
   update   Extract HTTP routes and write an OpenAPI or TypeSpec document
   help, h  Shows a list of commands or help for one command

GLOBAL OPTIONS:
   --verbose      Verbose logging (default: false)
   --help, -h     show help
   --version, -v  print the version

COPYRIGHT:
   (c) 2024-2026 EndpointElf LLC
```

```
endpointelf update --help
```
```
NAME:
   EndpointElf update - Extract HTTP routes and write an OpenAPI or TypeSpec document

USAGE:
   endpointelf update [options] <source-dir> [source-dir...]

OPTIONS:
   --base value, -b value                 Existing OpenAPI document to merge into (preserves summary, description, tags, info)
   --output value, -o value               Filepath to write the spec (default: openapi.yaml, or main.tsp for TypeSpec)
   --output.format value, --format value  Output format: openapi (default) or typespec (default: openapi)
   --config value, -c value               Path to an EndpointElf config file (endpointelf.yaml)
   --engine value                         Route detector: auto, stdlib, gorilla, gin, chi, or httprouter (default: auto)
   --openapi-version value                OpenAPI version to emit: 3.0.3 (default) or 3.1.1; aliases 3.0 and 3.1 (default: 3.0.3)
   --license-key value                    Offline license key (overrides config license.key; ENDPOINTELF_LICENSE_KEY is also honored)
   --help, -h                             show help
```

`--verbose` is a global flag and goes before the command, for example `endpointelf --verbose update ./pkg/api/`.
