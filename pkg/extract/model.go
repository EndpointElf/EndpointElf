package extract

// Spec is the framework-neutral description of HTTP routes found in Go source.
type Spec struct {
	// Title is a best-effort API title, usually the module path's last element.
	Title string
	// Version is left empty unless a module version is known.
	Version string
	// Routes are unique by Method + Path. Order is stable: source order, then method.
	Routes []Route
	// Schemas are named request/response types keyed by OpenAPI component name.
	Schemas map[string]*Schema
	// SecuritySchemes are auth schemes referenced by Route.Security, keyed
	// for OpenAPI components.securitySchemes. Order is by Name.
	SecuritySchemes []SecurityScheme
	// Warnings are deterministic messages about issues such as route paths
	// that could not be resolved. They do not fail extraction.
	Warnings []string
}

// Route is one HTTP operation extracted from source.
type Route struct {
	Method      string
	Path        string
	Name        string
	Summary     string
	Description string
	Framework   string
	Params      []Param
	RequestBody *Body
	Responses   []Response
	// Security is the OpenAPI list of alternative requirement objects
	// ([{bearerAuth: []}, {apiKeyAuth: []}] is OR; [{apiKeyAuth: [],
	// bearerAuth: []}] is AND). Empty means no security. An empty
	// requirement object {} is a public OR alternative.
	Security []SecurityRequirement
	// matcherHeaders are gorilla Headers/HeadersRegexp names that are
	// route-match prerequisites. Schemes derived from them are conjunctive
	// with other schemes on the operation.
	matcherHeaders []string
	Source         Source
	// MethodDefaulted is true when the source did not specify an HTTP method
	// and the extractor filled in a default.
	MethodDefaulted bool
	// fromChiWrap is set on routes emitted by chi field-wrapper traversal.
	// Legacy generic-wrapper hits stay false so unprefixed duplicates can
	// be dropped without removing valid dual-mount chiwrap routes.
	fromChiWrap bool
}

// SecurityScheme is a framework-neutral OpenAPI security scheme.
type SecurityScheme struct {
	// Name is the components.securitySchemes key (bearerAuth, apiKeyAuth, …).
	Name string
	// Type is "http" or "apiKey".
	Type string
	// Scheme is "bearer" or "basic" when Type is "http".
	Scheme string
	// In is "header" or "cookie" when Type is "apiKey".
	In string
	// HeaderName is the header or cookie name when Type is "apiKey".
	HeaderName  string
	Description string
}

// SecurityRequirement is one OpenAPI security requirement object.
// Keys are scheme names; values are scopes (empty for http/apiKey).
type SecurityRequirement map[string][]string

// Param is a path, query, or header parameter.
type Param struct {
	Name     string
	In       string // path, query, header
	Required bool
	Schema   *Schema
	Pattern  string
	Example  string
	// queryInferred is true when Required was set by a missing/empty query
	// reject in this PR's analysis. Merge drops that flag when another
	// mechanism already required the parameter, so later stripping of
	// inferred requiredness leaves gin/gorilla required flags intact.
	queryInferred bool
	// formInferred is true when requiredness depends only on FormValue.
	// Direct Query.Get evidence clears this so POST does not drop it.
	// finishRoute keeps form-only parameters required only on GET/HEAD.
	formInferred bool
}

// Body is a request or response payload.
type Body struct {
	ContentType string
	Schema      *Schema
	Required    bool
	// Example is a literal value observed in source (composite lit, string, etc).
	Example any
	// Alternates are additional content types for the same payload, such as
	// text/plain alongside application/json when a handler accepts both.
	Alternates []*Body
	// peek is true when a helper still returns the original body bytes
	// for a later payload parse. Peek schemas lose to a later defining
	// decode of the same content type.
	peek bool
	// discarded is true when this schema came from an Unmarshal/Decode
	// whose error was ignored. A later error-checked decode of the same
	// body outranks it. Unlike peek, discarded does not hide the schema
	// from dual JSON+text reconstruction.
	discarded bool
	// fromResult is true when the schema came from a parser helper's
	// returned value type (FileFromJSON → File). That outranks internal
	// Unmarshal/Decode targets such as a nested metadata wrapper.
	fromResult bool
	// fromUnknownCode is true when this body was attached to an implicit
	// 200 after WriteHeader with an unresolved status. A later body from a
	// known status (writeJSON(w, StatusOK, Success)) replaces it.
	fromUnknownCode bool
}

// Response is one status code the handler can produce.
type Response struct {
	Status      int
	Description string
	Headers     []Header
	Body        *Body
}

// Header is a response header observed in the handler.
type Header struct {
	Name        string
	Description string
	Schema      *Schema
}

// Schema is a JSON Schema-like description of a Go type.
type Schema struct {
	Name        string
	Type        string
	Format      string
	Ref         string
	Description string
	Properties  []Prop
	Items       *Schema
	Required    []string
	Pattern     string
	Additional  *Schema
	Nullable    bool
	Example     any
	OneOf       []*Schema
	AnyOf       []*Schema
	// queryConvConflict is set when strconv conversions of a query
	// parameter disagreed. Type stays "string" in emitted specs; later
	// conversions must not treat it as an unconverted string.
	queryConvConflict bool
}

// Prop is a named field of an object schema.
type Prop struct {
	Name   string
	Schema *Schema
}

// Source points at the route registration in Go source.
type Source struct {
	File string
	Line int
}

// Framework identifiers recorded on Route.Framework.
const (
	FrameworkStdlib     = "stdlib"
	FrameworkGorilla    = "gorilla"
	FrameworkGin        = "gin"
	FrameworkChi        = "chi"
	FrameworkHttpRouter = "httprouter"
)

// MatcherHeaders returns gorilla Headers/HeadersRegexp names that are
// route-match prerequisites. The slice is a copy.
func (r Route) MatcherHeaders() []string {
	if len(r.matcherHeaders) == 0 {
		return nil
	}
	return append([]string(nil), r.matcherHeaders...)
}

// Parameter locations.
const (
	InPath   = "path"
	InQuery  = "query"
	InHeader = "header"
	InCookie = "cookie"
)
