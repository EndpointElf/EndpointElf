package extract_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/EndpointElf/EndpointElf/pkg/openapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

const issue148Src = `package main

import (
	"encoding/json"
	jsontag "encoding/json"
	"encoding/xml"
	"net/http"
	"time"
)

type Result struct {
	Name string ` + "`json:\"name\" xml:\"name\"`" + `
}

func (r Result) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"display": r.Name, "active": true})
}

type Stamp struct{ Value string }

func (s Stamp) MarshalJSON() ([]byte, error) { return json.Marshal(s.Value) }

type PtrOut struct {
	N int ` + "`json:\"n\"`" + `
}

func (p *PtrOut) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"count": p.N})
}

type Box struct {
	Item   Result           ` + "`json:\"item\"`" + `
	Tags   []Stamp          ` + "`json:\"tags\"`" + `
	ByName map[string]Stamp ` + "`json:\"byName\"`" + `
}

type AliasImport struct {
	Label string ` + "`json:\"label\"`" + `
}

func (a AliasImport) MarshalJSON() ([]byte, error) {
	return jsontag.Marshal(map[string]any{"label": a.Label, "ok": true})
}

type Local struct {
	Title string ` + "`json:\"title\"`" + `
}

func (l Local) MarshalJSON() ([]byte, error) {
	m := map[string]any{"title": l.Title, "ok": true}
	return json.Marshal(m)
}

type Either struct {
	Flag bool
	Name string
}

func (e Either) MarshalJSON() ([]byte, error) {
	if e.Flag {
		return json.Marshal(map[string]any{"on": true})
	}
	return json.Marshal(map[string]any{"name": e.Name, "on": false})
}

type Node struct {
	Name string ` + "`json:\"name\"`" + `
	Next *Node  ` + "`json:\"next,omitempty\"`" + `
}

func (n Node) MarshalJSON() ([]byte, error) {
	type Alias Node
	return json.Marshal(struct {
		Alias
		Kind string ` + "`json:\"kind\"`" + `
	}{Alias: Alias(n), Kind: "node"})
}

type Timed struct {
	When time.Time       ` + "`json:\"when\"`" + `
	Raw  json.RawMessage ` + "`json:\"raw\"`" + `
	Num  json.Number     ` + "`json:\"num\"`" + `
}

type Opaque struct {
	N int ` + "`json:\"n\"`" + `
}

func (o Opaque) MarshalJSON() ([]byte, error) {
	return []byte(` + "`" + `{"hidden":true}` + "`" + `), nil
}

func custom(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Result{Name: "a"})
}

func stamp(w http.ResponseWriter, r *http.Request) {
	var s Stamp
	json.NewDecoder(r.Body).Decode(&s)
	json.NewEncoder(w).Encode(s)
}

func postResult(w http.ResponseWriter, r *http.Request) {
	var v Result
	json.NewDecoder(r.Body).Decode(&v)
	json.NewEncoder(w).Encode(v)
}

func ptrOut(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(&PtrOut{N: 2})
}

func box(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Box{})
}

func aliasImp(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(AliasImport{Label: "x"})
}

func local(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Local{Title: "t"})
}

func either(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Either{})
}

func node(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Node{Name: "root"})
}

func timed(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Timed{})
}

func opaque(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Opaque{N: 1})
}

func xmlCustom(w http.ResponseWriter, r *http.Request) {
	xml.NewEncoder(w).Encode(Result{Name: "a"})
}

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /custom", custom)
	m.HandleFunc("POST /stamp", stamp)
	m.HandleFunc("POST /result", postResult)
	m.HandleFunc("GET /ptr", ptrOut)
	m.HandleFunc("GET /box", box)
	m.HandleFunc("GET /alias-import", aliasImp)
	m.HandleFunc("GET /local", local)
	m.HandleFunc("GET /either", either)
	m.HandleFunc("GET /node", node)
	m.HandleFunc("GET /timed", timed)
	m.HandleFunc("GET /opaque", opaque)
	m.HandleFunc("GET /xml-custom", xmlCustom)
	http.ListenAndServe(":8080", m)
}
`

func TestExtract_Issue148MarshalJSONSchemas(t *testing.T) {
	spec := extractStdlibSrc(t, issue148Src)
	got := indexRoutes(spec)

	custom := got["GET /custom"]
	customOK := responseByStatus(custom, http.StatusOK)
	require.NotNil(t, customOK)
	require.NotNil(t, customOK.Body)
	require.Equal(t, "application/json", customOK.Body.ContentType)
	customSch := bodySchema(spec, customOK.Body)
	require.NotNil(t, customSch)
	require.True(t, hasProp(customSch, "display"), "MarshalJSON map keys must be the response schema")
	require.True(t, hasProp(customSch, "active"))
	require.False(t, hasProp(customSch, "name"), "Go struct fields must not replace MarshalJSON output")
	require.Equal(t, "string", propType(customSch, "display"))
	require.Equal(t, "boolean", propType(customSch, "active"))

	stamp := got["POST /stamp"]
	require.NotNil(t, stamp.RequestBody)
	stampReq := bodySchema(spec, stamp.RequestBody)
	require.NotNil(t, stampReq)
	require.True(t, hasProp(stampReq, "Value"), "request decode must keep struct fields")
	require.Equal(t, "string", propType(stampReq, "Value"))
	stampOK := responseByStatus(stamp, http.StatusOK)
	require.NotNil(t, stampOK)
	require.NotNil(t, stampOK.Body)
	stampOut := bodySchema(spec, stampOK.Body)
	require.NotNil(t, stampOut)
	require.Equal(t, "string", stampOut.Type, "Stamp.MarshalJSON encodes a JSON string")
	require.False(t, hasProp(stampOut, "Value"))

	post := got["POST /result"]
	require.NotNil(t, post.RequestBody)
	postReq := bodySchema(spec, post.RequestBody)
	require.True(t, hasProp(postReq, "name"), "POST body still decodes Result struct fields")
	require.False(t, hasProp(postReq, "display"))
	postOK := responseByStatus(post, http.StatusOK)
	postOut := bodySchema(spec, postOK.Body)
	require.True(t, hasProp(postOut, "display"))
	require.False(t, hasProp(postOut, "name"))

	ptrOK := responseByStatus(got["GET /ptr"], http.StatusOK)
	ptrSch := bodySchema(spec, ptrOK.Body)
	require.True(t, hasProp(ptrSch, "count"), "pointer-receiver MarshalJSON")
	require.False(t, hasProp(ptrSch, "n"))

	boxOK := responseByStatus(got["GET /box"], http.StatusOK)
	boxSch := bodySchema(spec, boxOK.Body)
	require.NotNil(t, boxSch)
	item := resolveSchema(spec, propSchema(boxSch, "item"))
	require.True(t, hasProp(item, "display"), "nested MarshalJSON field")
	require.False(t, hasProp(item, "name"))
	tags := resolveSchema(spec, propSchema(boxSch, "tags"))
	require.Equal(t, "array", tags.Type)
	require.NotNil(t, tags.Items)
	tagItems := resolveSchema(spec, tags.Items)
	require.Equal(t, "string", tagItems.Type)
	byName := resolveSchema(spec, propSchema(boxSch, "byName"))
	require.Equal(t, "object", byName.Type)
	require.NotNil(t, byName.Additional)
	require.Equal(t, "string", resolveSchema(spec, byName.Additional).Type)

	aliasOK := responseByStatus(got["GET /alias-import"], http.StatusOK)
	aliasSch := bodySchema(spec, aliasOK.Body)
	require.True(t, hasProp(aliasSch, "label"))
	require.True(t, hasProp(aliasSch, "ok"))
	require.Equal(t, "boolean", propType(aliasSch, "ok"))

	localOK := responseByStatus(got["GET /local"], http.StatusOK)
	localSch := bodySchema(spec, localOK.Body)
	require.True(t, hasProp(localSch, "title"))
	require.True(t, hasProp(localSch, "ok"))

	eitherOK := responseByStatus(got["GET /either"], http.StatusOK)
	eitherSch := bodySchema(spec, eitherOK.Body)
	require.True(t, hasProp(eitherSch, "on"))
	require.Contains(t, eitherSch.Required, "on")
	require.True(t, hasProp(eitherSch, "name"))
	require.NotContains(t, eitherSch.Required, "name")

	nodeOK := responseByStatus(got["GET /node"], http.StatusOK)
	nodeSch := bodySchema(spec, nodeOK.Body)
	require.True(t, hasProp(nodeSch, "name"))
	require.True(t, hasProp(nodeSch, "kind"))
	require.True(t, hasProp(nodeSch, "next"))

	timedOK := responseByStatus(got["GET /timed"], http.StatusOK)
	timedSch := bodySchema(spec, timedOK.Body)
	when := resolveSchema(spec, propSchema(timedSch, "when"))
	require.Equal(t, "string", when.Type)
	require.Equal(t, "date-time", when.Format)
	raw := resolveSchema(spec, propSchema(timedSch, "raw"))
	require.Equal(t, "object", raw.Type)
	num := resolveSchema(spec, propSchema(timedSch, "num"))
	require.Equal(t, "object", num.Type)

	opaqueOK := responseByStatus(got["GET /opaque"], http.StatusOK)
	opaqueSch := bodySchema(spec, opaqueOK.Body)
	require.True(t, hasProp(opaqueSch, "n"), "opaque MarshalJSON falls back to struct fields")
	require.False(t, hasProp(opaqueSch, "hidden"))

	xmlOK := responseByStatus(got["GET /xml-custom"], http.StatusOK)
	require.NotNil(t, xmlOK)
	require.Equal(t, "application/xml", xmlOK.Body.ContentType)
	xmlSch := bodySchema(spec, xmlOK.Body)
	require.True(t, hasProp(xmlSch, "name"), "XML encode must not use MarshalJSON")
	require.False(t, hasProp(xmlSch, "display"))

	doc := openapi.FromSpec(spec)
	require.NotNil(t, doc)
	customItem := doc.Paths.Find("/custom")
	require.NotNil(t, customItem)
	require.NotNil(t, customItem.Get)
	customMedia := customItem.Get.Responses.Value("200").Value.Content["application/json"]
	require.NotNil(t, customMedia)
	oaCustom := resolveOpenAPISchema(t, doc, customMedia.Schema)
	require.Contains(t, oaCustom.Properties, "display")
	require.Contains(t, oaCustom.Properties, "active")
	require.NotContains(t, oaCustom.Properties, "name")
	require.True(t, oaCustom.Properties["display"].Value.Type.Is(openapi3.TypeString))
	require.True(t, oaCustom.Properties["active"].Value.Type.Is(openapi3.TypeBoolean))

	stampItem := doc.Paths.Find("/stamp")
	require.NotNil(t, stampItem)
	require.NotNil(t, stampItem.Post)
	stampMedia := stampItem.Post.Responses.Value("200").Value.Content["application/json"]
	oaStamp := resolveOpenAPISchema(t, doc, stampMedia.Schema)
	require.True(t, oaStamp.Type.Is(openapi3.TypeString))
	stampReqMedia := stampItem.Post.RequestBody.Value.Content["application/json"]
	oaStampReq := resolveOpenAPISchema(t, doc, stampReqMedia.Schema)
	require.Contains(t, oaStampReq.Properties, "Value")

	tsp := typespecFromSpec(t, spec)
	require.Contains(t, tsp, "display: string")
	require.Contains(t, tsp, "active: boolean")
	resultModel := typespecModelSection(tsp, "Result")
	require.NotEmpty(t, resultModel)
	require.Contains(t, resultModel, "display: string")
	require.Contains(t, resultModel, "active: boolean")
	require.NotContains(t, resultModel, "name: string")
	stampTSP := typespecRouteSection(tsp, "/stamp")
	_, stampResults := typespecOpParamsAndResults(stampTSP)
	stamp200 := typespecStatusSection(stampResults, 200)
	require.Contains(t, stamp200, "@body body: string")
}

func typespecModelSection(tsp, name string) string {
	marker := "model " + name + " {"
	start := strings.Index(tsp, marker)
	if start < 0 {
		return ""
	}
	rest := tsp[start:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		return rest
	}
	return rest[:end+2]
}

func resolveOpenAPISchema(t *testing.T, doc *openapi3.T, ref *openapi3.SchemaRef) *openapi3.Schema {
	t.Helper()
	require.NotNil(t, ref)
	if ref.Ref != "" {
		name := strings.TrimPrefix(ref.Ref, "#/components/schemas/")
		got := doc.Components.Schemas[name]
		require.NotNil(t, got, "missing component %s", name)
		require.NotNil(t, got.Value)
		return got.Value
	}
	require.NotNil(t, ref.Value)
	return ref.Value
}

func issue148ReviewSrc(decodeFirst bool) string {
	envHandles := `	m.HandleFunc("POST /envelope", readEnv)
	m.HandleFunc("GET /envelope", writeEnv)
`
	if !decodeFirst {
		envHandles = `	m.HandleFunc("GET /envelope", writeEnv)
	m.HandleFunc("POST /envelope", readEnv)
`
	}
	return `package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"time"
)

type Stamp struct {
	Value string ` + "`json:\"Value\" xml:\"Value\"`" + `
}

func (s Stamp) MarshalJSON() ([]byte, error) { return json.Marshal(s.Value) }

type Envelope struct {
	Stamp Stamp ` + "`json:\"stamp\" xml:\"stamp\"`" + `
}

type Opts struct {
	Mode string ` + "`json:\"mode\"`" + `
}

type File struct {
	Header string ` + "`json:\"header\"`" + `
	opts   *Opts
}

func (f *File) MarshalJSON() ([]byte, error) {
	type Aux struct {
		File
		Opts *Opts ` + "`json:\"opts\"`" + `
	}
	return json.Marshal(Aux{File: *f, Opts: f.opts})
}

type Packet struct {
	Flag bool
}

func (p Packet) MarshalJSON() ([]byte, error) {
	if p.Flag {
		type wire struct {
			Items []Stamp ` + "`json:\"items\"`" + `
		}
		return json.Marshal(wire{})
	}
	type wire struct {
		Items []json.RawMessage ` + "`json:\"items\"`" + `
	}
	return json.Marshal(wire{})
}

type Pair struct {
	A int ` + "`json:\"a\"`" + `
	B int ` + "`json:\"b\"`" + `
}

type When struct {
	At time.Time ` + "`json:\"at\"`" + `
}

func readEnv(w http.ResponseWriter, r *http.Request) {
	var v Envelope
	json.NewDecoder(r.Body).Decode(&v)
}

func writeEnv(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Envelope{Stamp: Stamp{Value: "ok"}})
}

func xmlEnv(w http.ResponseWriter, r *http.Request) {
	xml.NewEncoder(w).Encode(Envelope{})
}

func writeFile(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(&File{})
}

func writeFileVal(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(File{})
}

func writePacket(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(Packet{})
}

func postPair(w http.ResponseWriter, r *http.Request) {
	var v Pair
	json.NewDecoder(r.Body).Decode(&v)
	json.NewEncoder(w).Encode(v)
}

func postWhen(w http.ResponseWriter, r *http.Request) {
	var v When
	json.NewDecoder(r.Body).Decode(&v)
	json.NewEncoder(w).Encode(v)
}

func main() {
	m := http.NewServeMux()
` + envHandles + `	m.HandleFunc("GET /xml-envelope", xmlEnv)
	m.HandleFunc("GET /file", writeFile)
	m.HandleFunc("GET /file-val", writeFileVal)
	m.HandleFunc("GET /packet", writePacket)
	m.HandleFunc("POST /pair", postPair)
	m.HandleFunc("POST /when", postWhen)
	http.ListenAndServe(":8080", m)
}
`
}

func TestExtract_Issue148ReviewFixes(t *testing.T) {
	t.Run("decode then encode", func(t *testing.T) {
		assertIssue148Review(t, extractStdlibSrc(t, issue148ReviewSrc(true)))
	})
	t.Run("encode then decode", func(t *testing.T) {
		assertIssue148Review(t, extractStdlibSrc(t, issue148ReviewSrc(false)))
	})
}

func assertIssue148Review(t *testing.T, spec *extract.Spec) {
	t.Helper()
	got := indexRoutes(spec)

	envIn := got["POST /envelope"]
	require.NotNil(t, envIn.RequestBody)
	envReq := bodySchema(spec, envIn.RequestBody)
	require.True(t, hasProp(envReq, "stamp"), "request Envelope keeps struct fields")
	stampReq := resolveSchema(spec, propSchema(envReq, "stamp"))
	require.True(t, hasProp(stampReq, "Value"), "decoded Stamp is an object")
	require.Equal(t, "string", propType(stampReq, "Value"))

	envOut := responseByStatus(got["GET /envelope"], http.StatusOK)
	require.NotNil(t, envOut)
	envSch := bodySchema(spec, envOut.Body)
	require.True(t, hasProp(envSch, "stamp"))
	stampOut := resolveSchema(spec, propSchema(envSch, "stamp"))
	require.Equal(t, "string", stampOut.Type, "encoded Stamp is a JSON string regardless of handler order")
	require.False(t, hasProp(stampOut, "Value"))

	if ex, ok := envOut.Body.Example.(map[string]any); ok {
		if stampEx, exists := ex["stamp"]; exists {
			_, isObj := stampEx.(map[string]any)
			require.False(t, isObj, "example stamp must not contradict string schema")
		}
	}

	xmlOK := responseByStatus(got["GET /xml-envelope"], http.StatusOK)
	require.Equal(t, "application/xml", xmlOK.Body.ContentType)
	xmlSch := bodySchema(spec, xmlOK.Body)
	xmlStamp := resolveSchema(spec, propSchema(xmlSch, "stamp"))
	require.True(t, hasProp(xmlStamp, "Value"), "XML must not use MarshalJSON")

	fileOK := responseByStatus(got["GET /file"], http.StatusOK)
	fileSch := bodySchema(spec, fileOK.Body)
	require.True(t, hasProp(fileSch, "header"), "embedded File fields must be preserved")
	require.True(t, hasProp(fileSch, "opts"))
	require.False(t, hasProp(fileSch, "Header"))
	fileValOK := responseByStatus(got["GET /file-val"], http.StatusOK)
	fileValSch := bodySchema(spec, fileValOK.Body)
	require.True(t, hasProp(fileValSch, "header"), "value File does not call pointer MarshalJSON")
	require.False(t, hasProp(fileValSch, "opts"))
	if ex, ok := fileOK.Body.Example.(map[string]any); ok {
		require.NotEqual(t, map[string]any{}, ex, "empty object example contradicts File schema")
		if hasProp(fileSch, "header") && len(ex) > 0 {
			_, hasHeader := ex["header"]
			_, hasOnlyOpts := ex["opts"]
			require.False(t, !hasHeader && hasOnlyOpts, "example dropped File fields")
		}
	}

	packetOK := responseByStatus(got["GET /packet"], http.StatusOK)
	packetSch := bodySchema(spec, packetOK.Body)
	require.False(t, schemaHasByteFormat(spec, packetSch, 0), "json.RawMessage must not be format:byte")
	require.True(t, packetHasStampItems(spec, packetSch), "local wire []Stamp branch must be kept")
	require.True(t, packetHasRawItems(spec, packetSch), "local wire []json.RawMessage branch must be kept")

	pair := got["POST /pair"]
	pairOK := responseByStatus(pair, http.StatusOK)
	require.NotNil(t, pairOK)
	require.Equal(t, schemaRef(pair.RequestBody), schemaRef(pairOK.Body),
		"types without custom marshalers keep a single component")
	when := got["POST /when"]
	whenOK := responseByStatus(when, http.StatusOK)
	require.NotNil(t, whenOK)
	require.Equal(t, schemaRef(when.RequestBody), schemaRef(whenOK.Body),
		"well-known MarshalJSON fields must not split components")
}

func packetHasStampItems(spec *extract.Spec, s *extract.Schema) bool {
	for _, items := range packetItemSchemas(spec, s) {
		el := resolveSchema(spec, items.Items)
		if el != nil && el.Type == "string" && el.Format != "byte" {
			return true
		}
	}
	return false
}

func packetHasRawItems(spec *extract.Spec, s *extract.Schema) bool {
	for _, items := range packetItemSchemas(spec, s) {
		el := resolveSchema(spec, items.Items)
		if el == nil {
			continue
		}
		if el.Format == "byte" || el.Type == "string" {
			continue
		}
		// Permissive object (or unconstrained) JSON, not base64.
		if el.Type == "object" || el.Type == "" {
			return true
		}
	}
	return false
}

func packetItemSchemas(spec *extract.Spec, s *extract.Schema) []*extract.Schema {
	s = resolveSchema(spec, s)
	items := resolveSchema(spec, propSchema(s, "items"))
	if items == nil {
		return nil
	}
	if len(items.OneOf) > 0 {
		var out []*extract.Schema
		for _, o := range items.OneOf {
			if got := resolveSchema(spec, o); got != nil {
				out = append(out, got)
			}
		}
		return out
	}
	if len(items.AnyOf) > 0 {
		var out []*extract.Schema
		for _, o := range items.AnyOf {
			if got := resolveSchema(spec, o); got != nil {
				out = append(out, got)
			}
		}
		return out
	}
	return []*extract.Schema{items}
}

func schemaHasByteFormat(spec *extract.Spec, s *extract.Schema, depth int) bool {
	if s == nil || depth > 12 {
		return false
	}
	s = resolveSchema(spec, s)
	if s == nil {
		return false
	}
	if s.Format == "byte" {
		return true
	}
	if schemaHasByteFormat(spec, s.Items, depth+1) || schemaHasByteFormat(spec, s.Additional, depth+1) {
		return true
	}
	for _, p := range s.Properties {
		if schemaHasByteFormat(spec, p.Schema, depth+1) {
			return true
		}
	}
	for _, o := range s.OneOf {
		if schemaHasByteFormat(spec, o, depth+1) {
			return true
		}
	}
	for _, o := range s.AnyOf {
		if schemaHasByteFormat(spec, o, depth+1) {
			return true
		}
	}
	return false
}
