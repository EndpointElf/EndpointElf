---
weight: 10
seoTitle: gorilla/mux OpenAPI Generation Example
description: See a gorilla/mux POST handler and the OpenAPI 3.0.3 document EndpointElf generates from it, including request and response schemas.
---

# Example

Given a sample Go project with HTTP routes running EndpointElf will generate an OpenAPI document like the following:

{{< columns >}}

```go
package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func main() {
	handler := mux.NewRouter()
	handler.
		Methods("POST").
		Path("/comments").
		HandlerFunc(handleNewComment)
}

func handleNewComment(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("X-User-ID")

	var req CreateComment
	json.NewDecoder(r.Body).Decode(&req)

	if err := req.Validate(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	comment, err := saveComment(userID, req)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(comment)
}

type CreateComment struct {
	Text string
}

func (c CreateComment) Validate() error {
	return nil
}

func saveComment(userID string, req CreateComment) (*Comment, error) {
	return nil, nil
}

type Comment struct {
	Author    string
	Text      string
	CreatedAt time.Time
}
```

<--->

```yaml
openapi: 3.0.3
info:
  contact: {}
  description: API for managing comments
  license:
    name: ""
  title: API
  version: 1.0.0
paths:
  /comments:
    post:
      responses:
        "200":
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Comment'
          description: Successful operation
          headers:
            Content-Type:
              description: application/json
              schema:
                type: string
        "400":
          content:
            application/json:
              schema:
                type: string
          description: Bad request
        default:
          description: ""
components:
  schemas:
    Comment:
      properties:
        Author:
          type: string
        CreatedAt:
          format: date-time
          type: string
        Text:
          type: string
      type: object
    CreateComment:
      properties:
        Text:
          type: string
      type: object
```

{{< /columns >}}

EndpointElf type-checks the module and walks the AST with `go/types`. It does not send source to an AI model.

Try out [EndpointElf](/docs/introduction/install/) today on your Go project. The [CLI reference](/docs/usage/cli/) lists flags for output path, router, and OpenAPI version.

### **Open Source Examples**

We have a [repository of generated specifications](https://github.com/EndpointElf/examples) from open-source HTTP servers.
