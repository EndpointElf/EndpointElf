package extract

import "testing"

func TestHttpRouterOpenAPIPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in    string
		path  string
		names []string
	}{
		{"/users/:id/files/*filepath", "/users/{id}/files/{filepath}", []string{"id", "filepath"}},
		{"/users/{id}/files/{filepath}", "/users/{id}/files/{filepath}", []string{"id", "filepath"}},
		{"/users/:user-id", "/users/{user-id}", []string{"user-id"}},
		{"/users/: id", "/users/{ id}", []string{" id"}},
		{"/v:version", "/v{version}", []string{"version"}},
		{"/:id...", "/{id...}", []string{"id..."}},
		{"/:$", "/{$}", []string{"$"}},
		{"/*path...", "/{path...}", []string{"path..."}},
		{"/{id...}", "/{id...}", []string{"id..."}},
		{"/{$}", "/{$}", []string{"$"}},
	}
	for _, tc := range cases {
		path, params := httpRouterOpenAPIPath(tc.in)
		if path != tc.path {
			t.Fatalf("%s: path=%q want %q", tc.in, path, tc.path)
		}
		if len(params) != len(tc.names) {
			t.Fatalf("%s: params=%v want names %v", tc.in, params, tc.names)
		}
		for i, name := range tc.names {
			if params[i].Name != name {
				t.Fatalf("%s: param[%d]=%q want %q", tc.in, i, params[i].Name, name)
			}
			if params[i].In != InPath || !params[i].Required {
				t.Fatalf("%s: param[%d]=%+v", tc.in, i, params[i])
			}
			if params[i].Schema == nil || params[i].Schema.Type != "string" {
				t.Fatalf("%s: param[%d] schema=%v", tc.in, i, params[i].Schema)
			}
		}

		again, againParams := httpRouterOpenAPIPath(path)
		if again != path {
			t.Fatalf("%s: double-convert path=%q", tc.in, again)
		}
		if len(againParams) != len(params) {
			t.Fatalf("%s: double-convert params=%v", tc.in, againParams)
		}
		for i := range params {
			if againParams[i].Name != params[i].Name {
				t.Fatalf("%s: double-convert param[%d]=%q want %q", tc.in, i, againParams[i].Name, params[i].Name)
			}
		}
	}
}

func TestHttpRouterOpenAPIPath_LeadingSpaceParamSurvivesFilter(t *testing.T) {
	t.Parallel()
	path, params := httpRouterOpenAPIPath("/users/: id")
	if path != "/users/{ id}" {
		t.Fatalf("path=%q", path)
	}
	if len(params) != 1 || params[0].Name != " id" {
		t.Fatalf("params=%v", params)
	}
	foreign := Param{Name: "repo_name", In: InPath, Required: true, Schema: &Schema{Type: "string"}}
	got := filterParamsToPathTemplate(append(append([]Param(nil), params...), foreign), path)
	if len(got) != 1 || got[0].Name != " id" {
		t.Fatalf("filtered=%v", got)
	}
}
