package openapi

import "github.com/getkin/kin-openapi/openapi3"

// pathKeysInOrder returns path keys in recorded document order when
// Paths.Origin.Fields lists them, then any remaining keys in kin-openapi's
// sorted Keys() order. Generation without a recorded order stays sorted.
func pathKeysInOrder(paths *openapi3.Paths) []string {
	if paths == nil || paths.Len() == 0 {
		return nil
	}
	return orderedExistingPathKeys(paths, originPathKeys(paths))
}

func originPathKeys(paths *openapi3.Paths) []string {
	if paths == nil || paths.Origin == nil {
		return nil
	}
	out := make([]string, 0, len(paths.Origin.Fields))
	for _, loc := range paths.Origin.Fields {
		if loc.Name == "" {
			continue
		}
		out = append(out, loc.Name)
	}
	return out
}

func orderedExistingPathKeys(paths *openapi3.Paths, preferred []string) []string {
	if paths == nil {
		return nil
	}
	n := paths.Len()
	if n == 0 {
		return nil
	}
	seen := make(map[string]struct{}, n)
	out := make([]string, 0, n)
	for _, k := range preferred {
		if paths.Value(k) == nil {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	if len(out) == n {
		return out
	}
	for _, k := range paths.Keys() {
		if _, ok := seen[k]; ok {
			continue
		}
		out = append(out, k)
	}
	return out
}

func setPathKeyOrder(paths *openapi3.Paths, keys []string) {
	if paths == nil {
		return
	}
	fields := make(openapi3.FieldLocations, 0, len(keys))
	for _, k := range keys {
		fields = append(fields, openapi3.Location{Name: k})
	}
	orig := cloneOrigin(paths.Origin)
	if orig == nil {
		orig = &openapi3.Origin{}
	}
	orig.Fields = fields
	paths.Origin = orig
}

func cloneOrigin(in *openapi3.Origin) *openapi3.Origin {
	if in == nil {
		return nil
	}
	out := *in
	if len(in.Fields) > 0 {
		out.Fields = append(openapi3.FieldLocations(nil), in.Fields...)
	}
	return &out
}

func attachPathKeyOrder(doc *openapi3.T, yamlKeys []string) {
	if doc == nil || doc.Paths == nil || len(yamlKeys) == 0 {
		return
	}
	setPathKeyOrder(doc.Paths, orderedExistingPathKeys(doc.Paths, yamlKeys))
}

// applyMergedPathKeyOrder records existing base paths in base order, then
// newly discovered generated paths in generated order. Equivalent templates
// with different parameter names occupy the base path's position under the
// key present on out (the base template when a matching base path exists).
func applyMergedPathKeyOrder(base, generated, out *openapi3.Paths) {
	if out == nil {
		return
	}
	setPathKeyOrder(out, mergedPathKeyOrder(base, generated, out))
}

func mergedPathKeyOrder(base, generated, out *openapi3.Paths) []string {
	if out == nil {
		return nil
	}
	preferred := make([]string, 0, out.Len())
	seenShape := make(map[string]struct{}, out.Len())
	appendOut := func(key string) {
		if key == "" || out.Value(key) == nil {
			return
		}
		shape := templatedPathShape(key)
		if _, ok := seenShape[shape]; ok {
			return
		}
		seenShape[shape] = struct{}{}
		preferred = append(preferred, key)
	}
	resolve := func(key string) string {
		if out.Value(key) != nil {
			return key
		}
		canonical, item := findPathByTemplate(out, key)
		if item == nil {
			return ""
		}
		return canonical
	}
	if base != nil {
		for _, k := range pathKeysInOrder(base) {
			appendOut(resolve(k))
		}
	}
	if generated != nil {
		for _, k := range pathKeysInOrder(generated) {
			appendOut(resolve(k))
		}
	}
	return orderedExistingPathKeys(out, preferred)
}
