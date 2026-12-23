package api

import (
	"net/http"
	"net/url"
	"strconv"
)

// QueryParams mirrors watchman's api.QueryParams: a struct embedding url.Values
// with its own Get/GetAll helpers.
type QueryParams struct {
	url.Values
	valuesRead []string
}

func NewQueryParams(u *url.URL) *QueryParams {
	return &QueryParams{Values: u.Query()}
}

func NewQueryParamsErr(u *url.URL) (*QueryParams, error) {
	return &QueryParams{Values: u.Query()}, nil
}

func NewQueryParamsReq(r *http.Request) *QueryParams {
	return &QueryParams{Values: r.URL.Query()}
}

func NewFromConfig(u *url.URL) *QueryParams {
	return &QueryParams{Values: u.Query()}
}

func (q *QueryParams) Get(name string) string {
	q.valuesRead = append(q.valuesRead, name)
	return q.Values.Get(name)
}

func (q *QueryParams) GetAll(name string) []string {
	q.Get(name)
	return q.Values[name]
}

func (q *QueryParams) Limit() int {
	n, _ := strconv.Atoi(q.Get("limit"))
	return n
}

// One is a Get-style helper that is not named Get/Has/GetAll, so extract
// must follow the method body and bind the name parameter.
func (q *QueryParams) One(name string) string {
	return q.Values.Get(name)
}

func ReadSearch(q *QueryParams) {
	_ = q.Get("name")
	_ = q.GetAll("altNames")
}

// NewFixedQueryParams ignores u and returns constant values.
func NewFixedQueryParams(u *url.URL) *QueryParams {
	return &QueryParams{Values: url.Values{"importedGhost": {"1"}}}
}
