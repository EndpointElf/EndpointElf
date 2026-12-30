---
weight: 75
seoTitle: Fix Missing Routes in Go OpenAPI Specs
description: Fix missing routes, incomplete parameters or skipped directories when generating OpenAPI documents from Go code with EndpointElf.
---

# Troubleshoot

We appreciate you trying out EndpointElf on your projects and are working hard on improving its detection and extraction.
Reach out to [`support@endpointelf.com`](mailto:support@endpointelf.com) anytime for help running EndpointElf. The [CLI reference](/docs/usage/cli/) and [configuration](/docs/usage/configuration/) pages cover flags, `endpointelf.yaml`, and route filters.

### **Route was not extracted**
   **Cause**: EndpointElf tries several strategies to find and extract HTTP routes, but not all possible paths are covered yet.

   **Solution**:
   - **Check Syntax**: Make sure the route is defined in a recognizable syntax, such as using `mux.HandleFunc` or `http.HandleFunc`.
   - **Open an Issue**: Report the issue (with sample code) to [EndpointElf's development team](https://github.com/EndpointElf/EndpointElf/issues).

{{< hint warning >}}
**Supported Code**
Currently EndpointElf supports Go standard library [`net/http`](https://pkg.go.dev/net/http#hdr-Servers) (including [`ServeMux`](https://pkg.go.dev/net/http#ServeMux)), [`gorilla/mux`](https://github.com/gorilla/mux), [`gin`](https://github.com/gin-gonic/gin), [`go-chi/chi`](https://github.com/go-chi/chi), and [`julienschmidt/httprouter`](https://github.com/julienschmidt/httprouter).
{{< /hint >}}

-------

### **Part of my route was missed or incorrect** (e.g., Query Parameters, Path Variables)
   **Cause**: If route parameters aren't explicitly documented or are built dynamically, EndpointElf may miss or misinterpret them. EndpointElf may miss some code patterns.

   **Solution**:
   - **Check Syntax**: Make sure the route is defined in a recognizable syntax, such as using `mux.HandleFunc` or `http.HandleFunc`.
   - **Open an Issue**: Report the issue (with sample code) to [EndpointElf's development team](https://github.com/EndpointElf/EndpointElf/issues).

{{< hint info >}}
**Code Patterns**
We are rapidly working on improving route detection in EndpointElf following common code patterns. If your project follows a unique
coding style it may be harder for EndpointElf to find routes.
{{< /hint >}}

-------

### **The OpenAPI document was invalid, incorrect, or missing details**
   **Cause**: Sometimes, EndpointElf may misinterpret data types if they are defined indirectly or via complex structures in Go.

   **Solution**:
   - **Specify Data Types Directly**: If possible, make the data types in your structs explicit (e.g., `string`, `int`) and avoid type aliases that might be confusing.
   - **Open an Issue**: Report the issue (with sample code) to [EndpointElf's development team](https://github.com/EndpointElf/EndpointElf/issues).

-------

### **EndpointElf ignores certain files or directories**
   **Cause**: EndpointElf skips some directories by default while walking source: `e2e/`, `test/`, `tests/`, `testing/`, `testutil/`, `testutils/`, `testhelper/`, `testhelpers/`, `examples/`, and `example/`, plus `vendor/` and hidden or underscore-prefixed directories. Packages named `testutil`, `testutils`, `testhelper`, `testhelpers`, or `testing`, `*_test` packages, and packages imported only by `_test.go` files are also skipped.

   **Solution**:
   - **Re-include skipped directories**: Set `includePaths` in the config file to re-include directories skipped by EndpointElf's default skip rules (such as `e2e/`, `examples/`, `testutil/`). `includePaths` cannot restore hidden or underscore-prefixed directories, which Go package discovery leaves out when scanning a parent directory.
   - **Skip additional paths**: Set `excludePaths` to skip prefixes or globs relative to the analyzed directory.
   - **Pass the directory on the command line**: Directories passed explicitly are analyzed even if default skip rules or `excludePaths` would skip them (for example `./examples`), except hidden or underscore-prefixed directories, which fail with "no Go packages found" even when passed explicitly.
   - **See configuration**: Details are in the [configuration](/docs/usage/configuration/) page.
   - **Open an Issue**: Report the issue (with sample code) to [EndpointElf's development team](https://github.com/EndpointElf/EndpointElf/issues).

-------
