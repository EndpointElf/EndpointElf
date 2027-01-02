## Merge into an existing spec (stdlib)

Hand-edited parameter descriptions, examples, and extra response headers stay on matching generated operations. A generated `Content-Type` response header is not added when the base response already exists; the media type is already in `response.content`. Existing paths stay in base document order (`/zebra` before `/items/{id}`); newly discovered routes such as `/alpha` are appended.

From this directory:

```
endpointelf update --base base.yaml -o merged.yaml ./
```

`--base` is the existing spec. The base must be OpenAPI 3; convert a Swagger 2.0 document first (for example with swagger2openapi). `-o merged.yaml` writes a named result so the committed output is not reused as the next merge base (`api.yaml` would be).

`make examples` regenerates this the same way: it writes to a fresh temp file with `--base base.yaml`, then copies that over `merged.yaml`.

### Code

```go
package main

import (
	"encoding/json"
	"net/http"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", getItem)
	mux.HandleFunc("GET /alpha", getAlpha)
	http.ListenAndServe(":8080", mux)
}

func getAlpha(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Item{ID: id, Name: "widget"})
}
```

### Existing spec (`base.yaml`)

`/zebra` is listed before `/items/{id}` so the base order is not alphabetical. The path parameter is documented with a description, a parameter-level example, and a schema example. The `200` response has an `X-Total-Count` header and no `Content-Type` header.

```yaml
openapi: 3.0.3
info:
  title: merge
  version: 1.0.0
paths:
  /zebra:
    get:
      operationId: getZebra
      responses:
        "200":
          description: Hand-documented route kept from the base spec
  "/items/{id}":
    get:
      operationId: getItemsId
      parameters:
        - name: id
          in: path
          description: Item ID
          required: true
          example: item_123
          schema:
            type: string
            example: item_123
      responses:
        "200":
          description: The requested item
          headers:
            X-Total-Count:
              schema:
                type: integer
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
        "400":
          description: Bad Request
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      required:
        - id
        - name
```

### Merged result (`merged.yaml`)

The generated `id` parameter does not replace the documented one. `X-Total-Count` stays; generated `Content-Type` is not added on the existing `200` response. `/zebra` stays first, `/items/{id}` stays second, and generated `/alpha` is appended.

```yaml
openapi: 3.0.3
info:
  title: merge
  version: 1.0.0
paths:
  /zebra:
    get:
      operationId: getZebra
      responses:
        "200":
          description: Hand-documented route kept from the base spec
  "/items/{id}":
    get:
      operationId: getItemsId
      parameters:
        - name: id
          in: path
          description: Item ID
          required: true
          schema:
            type: string
            example: item_123
          example: item_123
      responses:
        "200":
          description: The requested item
          headers:
            X-Total-Count:
              schema:
                type: integer
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
        "400":
          description: Bad Request
  /alpha:
    get:
      operationId: getAlpha
      responses:
        "200":
          description: OK
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
      required:
        - id
        - name
```
