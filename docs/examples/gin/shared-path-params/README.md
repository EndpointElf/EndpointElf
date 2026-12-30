## Shared path parameters (Gin)

A handler or middleware that reads several path parameters can be registered on more than one route. EndpointElf records only the placeholders that appear in each route template.

`GET /badges/{owner}` declares `owner`. `GET /badges/{owner}/{repo_name}` keeps both. Query and header parameters stay on every route that reads them.

Run:

```
endpointelf update ./
```
