package querywrapstub

import "net/url"

// X embeds url.Values so extract treats it as a query wrapper.
type X struct{ url.Values }

func (q X) Get(name string) string { return q.Values.Get(name) }

// NewFixedX ignores u and returns constant values.
func NewFixedX(u *url.URL) X {
	return X{Values: url.Values{"extGhost": {"1"}}}
}

// NewX returns request query values. Without constructor syntax in the
// analyzed module, extract cannot prove that and drops extReal.
func NewX(u *url.URL) X {
	return X{Values: u.Query()}
}
