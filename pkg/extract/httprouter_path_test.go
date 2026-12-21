package extract

import "testing"

func TestHttpRouterOpenAPIPath(t *testing.T) {
	t.Parallel()
	path, params := httpRouterOpenAPIPath("/users/:id/files/*filepath")
	if path != "/users/{id}/files/{filepath}" {
		t.Fatalf("path=%q", path)
	}
	if len(params) != 2 || params[0].Name != "id" || params[1].Name != "filepath" {
		t.Fatalf("params=%v", params)
	}

	again, againParams := httpRouterOpenAPIPath(path)
	if again != path {
		t.Fatalf("double-convert path=%q", again)
	}
	if len(againParams) != 2 || againParams[0].Name != "id" || againParams[1].Name != "filepath" {
		t.Fatalf("double-convert params=%v", againParams)
	}

	hyphen, hp := httpRouterOpenAPIPath("/users/:user-id")
	if hyphen != "/users/{user-id}" {
		t.Fatalf("hyphen path=%q", hyphen)
	}
	if len(hp) != 1 || hp[0].Name != "user-id" {
		t.Fatalf("hyphen params=%v", hp)
	}
}
