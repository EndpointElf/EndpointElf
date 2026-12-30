---
weight: 20
---

## Install

### Install with Go

Requires a Go toolchain. This is the supported install method until a GitHub Release is published.

```
go install github.com/EndpointElf/EndpointElf/cmd/endpointelf@latest
```

### Download a release binary

{{< hint info >}}
Pre-built GitHub Release archives are not available yet. Use `go install` above until a `v*` tag is published.
{{< /hint >}}

After a release is published, zip archives for Linux, macOS, and Windows (amd64 and arm64) will be on
[GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases).
SHA-256 checksums will be in `checksums.txt` on each release.

Set `TAG` to a published tag from that page (for example `v0.4.0`). The download commands below fail until that release exists.

{{< tabs "install-endpointelf" >}}

{{< tab "MacOS" >}}
### Download

Download `EndpointElf_darwin_arm64_<tag>.zip` (Apple Silicon) or `EndpointElf_darwin_amd64_<tag>.zip` (Intel) from [GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases) and unzip.

```
TAG=v0.4.0
wget https://github.com/EndpointElf/EndpointElf/releases/download/${TAG}/EndpointElf_darwin_arm64_${TAG}.zip
unzip EndpointElf_darwin_arm64_${TAG}.zip
chmod +x endpointelf
```

Move `endpointelf` into a directory on your `PATH` so you can change directories and still run it, for example:

```
mv endpointelf /usr/local/bin/
```

If `/usr/local/bin` is not writable, use a directory you control that is already on `PATH`, such as `$HOME/bin`. Add that directory to `PATH` in your shell profile if it is missing.

{{< /tab >}}

{{< tab "MacOS (Intel)" >}}
### Download

Download `EndpointElf_darwin_amd64_<tag>.zip` from [GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases) and unzip.

```
TAG=v0.4.0
wget https://github.com/EndpointElf/EndpointElf/releases/download/${TAG}/EndpointElf_darwin_amd64_${TAG}.zip
unzip EndpointElf_darwin_amd64_${TAG}.zip
chmod +x endpointelf
```

Move `endpointelf` into a directory on your `PATH` so you can change directories and still run it, for example:

```
mv endpointelf /usr/local/bin/
```

If `/usr/local/bin` is not writable, use a directory you control that is already on `PATH`, such as `$HOME/bin`. Add that directory to `PATH` in your shell profile if it is missing.

{{< /tab >}}

{{< tab "Linux" >}}
### Download

Download `EndpointElf_linux_amd64_<tag>.zip` or `EndpointElf_linux_arm64_<tag>.zip` from [GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases) and unzip.

```
TAG=v0.4.0
wget https://github.com/EndpointElf/EndpointElf/releases/download/${TAG}/EndpointElf_linux_amd64_${TAG}.zip
unzip EndpointElf_linux_amd64_${TAG}.zip
chmod +x endpointelf
```

Move `endpointelf` into a directory on your `PATH` so you can change directories and still run it, for example:

```
mv endpointelf /usr/local/bin/
```

If `/usr/local/bin` is not writable, use a directory you control that is already on `PATH`, such as `$HOME/bin`. Add that directory to `PATH` in your shell profile if it is missing.

{{< /tab >}}

{{< tab "Windows" >}}
### Download

In PowerShell, download `EndpointElf_windows_amd64_<tag>.zip` or `EndpointElf_windows_arm64_<tag>.zip` from [GitHub Releases](https://github.com/EndpointElf/EndpointElf/releases) and extract it. The archive contains `endpointelf.exe`.

```powershell
$TAG = "v0.4.0"
$asset = "EndpointElf_windows_amd64_$TAG.zip"
Invoke-WebRequest -Uri "https://github.com/EndpointElf/EndpointElf/releases/download/$TAG/$asset" -OutFile $asset
Expand-Archive -Path $asset -DestinationPath . -Force
```

Copy `endpointelf.exe` into a directory on your `PATH` so you can change directories and still run it:

```powershell
$installDir = Join-Path $env:LOCALAPPDATA "EndpointElf"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null
Copy-Item -Force .\endpointelf.exe (Join-Path $installDir "endpointelf.exe")
$env:Path = "$installDir;$env:Path"
```

To keep `endpointelf` on `PATH` in new terminals, add `%LOCALAPPDATA%\EndpointElf` to your user Path in System Properties, or run:

```powershell
$installDir = Join-Path $env:LOCALAPPDATA "EndpointElf"
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$installDir*") {
  [Environment]::SetEnvironmentVariable("Path", "$userPath;$installDir", "User")
}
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
