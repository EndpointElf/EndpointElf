package openapi

import (
	"fmt"
	"reflect"
	"sort"

	"github.com/getkin/kin-openapi/openapi3"
)

// FilterSecondaryPaths takes two OpenAPI documents and filters the secondary document
// to only include paths that exist in the primary document. This ensures that any
// additional routes in the secondary document are removed.
//
// Security scheme definitions from primary are kept. Secondary schemes whose
// names are absent from primary are added. If primary and secondary define the
// same scheme name with incompatible Values, and a retained secondary
// operation (operation-level security on a kept path) references that name,
// a local $ref alias that resolves to it, or a deeper local pointer into
// #/components/securitySchemes/{name}/..., FilterSecondaryPaths returns an
// error naming the conflicting scheme. Secondary alias-chain dependencies
// are expanded only when the output imports that alias from secondary; a
// compatible primary replacement of the alias does not pull those
// dependencies in. An unreferenced conflicting secondary definition is
// dropped with the primary definition kept.
// Compatible (deep-equal Value) definitions share the name.
func FilterSecondaryPaths(primary, secondary *openapi3.T) (*openapi3.T, error) {
	if primary == nil || secondary == nil {
		return nil, fmt.Errorf("both primary and secondary documents must be non-nil")
	}

	// Create a new filtered document based on the secondary
	filtered := &openapi3.T{
		OpenAPI: primary.OpenAPI,
		Info:    primary.Info,
		Servers: primary.Servers,
		Components: &openapi3.Components{
			Schemas:         make(map[string]*openapi3.SchemaRef),
			SecuritySchemes: make(openapi3.SecuritySchemes),
		},
		Security:     primary.Security,
		Tags:         primary.Tags,
		ExternalDocs: primary.ExternalDocs,
		Paths:        openapi3.NewPaths(),
	}

	// Copy schemas from primary to filtered
	if primary.Components != nil && primary.Components.Schemas != nil {
		for schemaName, schema := range primary.Components.Schemas {
			filtered.Components.Schemas[schemaName] = schema
		}
	}

	// Add schemas from secondary to filtered, if not already present
	if secondary.Components != nil && secondary.Components.Schemas != nil {
		for schemaName, schema := range secondary.Components.Schemas {
			if _, exists := filtered.Components.Schemas[schemaName]; !exists {
				filtered.Components.Schemas[schemaName] = schema
			}
		}
	}

	if primary.Components != nil && primary.Components.SecuritySchemes != nil {
		for name, scheme := range primary.Components.SecuritySchemes {
			filtered.Components.SecuritySchemes[name] = scheme
		}
	}
	// Only keep paths from secondary that exist in primary
	if primary.Paths != nil && secondary.Paths != nil {
		primaryPaths := primary.Paths.Map()
		secondaryPaths := secondary.Paths.Map()

		for primaryPath := range primaryPaths {
			if secondaryPath, exists := secondaryPaths[primaryPath]; exists {
				// If the path exists in both documents, copy it from secondary to filtered
				filtered.Paths.Set(primaryPath, secondaryPath)
			}
		}
	}

	if secondary.Components != nil && secondary.Components.SecuritySchemes != nil {
		retained := retainedOperationSchemeNames(filtered)
		primarySchemes := openapi3.SecuritySchemes{}
		if filtered.Components != nil {
			primarySchemes = filtered.Components.SecuritySchemes
		}
		// Follow secondary alias chains only for names the output actually
		// imports from secondary. A compatible primary replacement of an
		// alias does not pull in that alias's secondary dependencies.
		imported := map[string]struct{}{}
		for name := range retained {
			if _, inPrimary := primarySchemes[name]; !inPrimary {
				imported[name] = struct{}{}
				continue
			}
			// A compatible inline primary replacement does not pull secondary
			// dependencies. Unresolved $ref aliases that resolve to compatible
			// values are the same: keep the primary alias and skip secondary
			// targets. Fragment chains that do not resolve to values still
			// have to be followed so nested targets receive conflict checking.
			if unresolvedSecuritySchemeRef(primarySchemes[name]) && unresolvedSecuritySchemeRef(secondary.Components.SecuritySchemes[name]) &&
				!securitySchemeResolvedValuesCompatible(primarySchemes[name], secondary.Components.SecuritySchemes[name], primarySchemes, secondary.Components.SecuritySchemes) {
				imported[name] = struct{}{}
			}
		}
		followSecuritySchemeRefs(secondary.Components.SecuritySchemes, imported, primarySchemes)
		for name := range imported {
			retained[name] = struct{}{}
		}
		var conflicts []string
		for name, scheme := range secondary.Components.SecuritySchemes {
			existing, exists := filtered.Components.SecuritySchemes[name]
			if !exists {
				filtered.Components.SecuritySchemes[name] = scheme
				continue
			}
			if securitySchemeRefsCompatible(existing, scheme, primarySchemes, secondary.Components.SecuritySchemes) {
				continue
			}
			if _, ok := retained[name]; ok {
				conflicts = append(conflicts, name)
			}
		}
		if len(conflicts) > 0 {
			sort.Strings(conflicts)
			return nil, fmt.Errorf("conflicting security scheme %q", conflicts[0])
		}
	}

	pruneUnusedSecuritySchemes(filtered)

	// // Validate the resulting document // TODO(adam):
	// if err := filtered.Validate(context.Background()); err != nil {
	// 	return nil, fmt.Errorf("validation failed for filtered document: %w", err)
	// }

	return filtered, nil
}

func securitySchemeDefsCompatible(a, b *openapi3.SecuritySchemeRef) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Value != nil && b.Value != nil {
		return securitySchemeValuesCompatible(a.Value, b.Value)
	}
	return a.Ref == b.Ref && securitySchemeValuesCompatible(a.Value, b.Value)
}

func securitySchemeRefsCompatible(a, b *openapi3.SecuritySchemeRef, aSchemes, bSchemes openapi3.SecuritySchemes) bool {
	if a == nil || b == nil {
		return a == b
	}
	av := resolvedSecuritySchemeValue(aSchemes, a)
	bv := resolvedSecuritySchemeValue(bSchemes, b)
	if av != nil && bv != nil {
		return securitySchemeValuesCompatible(av, bv)
	}
	return securitySchemeDefsCompatible(a, b)
}

func securitySchemeResolvedValuesCompatible(a, b *openapi3.SecuritySchemeRef, aSchemes, bSchemes openapi3.SecuritySchemes) bool {
	av := resolvedSecuritySchemeValue(aSchemes, a)
	bv := resolvedSecuritySchemeValue(bSchemes, b)
	if av == nil || bv == nil {
		return false
	}
	return securitySchemeValuesCompatible(av, bv)
}

func resolvedSecuritySchemeValue(schemes openapi3.SecuritySchemes, ref *openapi3.SecuritySchemeRef) *openapi3.SecurityScheme {
	if ref == nil {
		return nil
	}
	seen := map[string]struct{}{}
	cur := ref
	for cur != nil {
		if cur.Ref == "" {
			return cur.Value
		}
		name := securitySchemeRefName(cur.Ref)
		if name == "" {
			return cur.Value
		}
		if _, ok := seen[name]; ok {
			return cur.Value
		}
		seen[name] = struct{}{}
		next, ok := schemes[name]
		if !ok || next == nil {
			return cur.Value
		}
		cur = next
	}
	return nil
}

func securitySchemeValuesCompatible(a, b *openapi3.SecurityScheme) bool {
	if a == nil || b == nil {
		return a == b
	}
	ac, bc := *a, *b
	ac.Origin, bc.Origin = nil, nil
	ac.Flows, bc.Flows = nil, nil
	if !reflect.DeepEqual(&ac, &bc) {
		return false
	}
	return oauthFlowsCompatible(a.Flows, b.Flows)
}

func oauthFlowsCompatible(a, b *openapi3.OAuthFlows) bool {
	if a == nil || b == nil {
		return a == b
	}
	ac, bc := *a, *b
	ac.Origin, bc.Origin = nil, nil
	ac.Implicit, bc.Implicit = nil, nil
	ac.Password, bc.Password = nil, nil
	ac.ClientCredentials, bc.ClientCredentials = nil, nil
	ac.AuthorizationCode, bc.AuthorizationCode = nil, nil
	if !reflect.DeepEqual(&ac, &bc) {
		return false
	}
	return oauthFlowCompatible(a.Implicit, b.Implicit) &&
		oauthFlowCompatible(a.Password, b.Password) &&
		oauthFlowCompatible(a.ClientCredentials, b.ClientCredentials) &&
		oauthFlowCompatible(a.AuthorizationCode, b.AuthorizationCode)
}

func oauthFlowCompatible(a, b *openapi3.OAuthFlow) bool {
	if a == nil || b == nil {
		return a == b
	}
	ac, bc := *a, *b
	ac.Origin, bc.Origin = nil, nil
	return reflect.DeepEqual(&ac, &bc)
}

func retainedOperationReferencesScheme(doc *openapi3.T, name string) bool {
	if name == "" {
		return false
	}
	retained := retainedOperationSchemeNames(doc)
	if doc != nil && doc.Components != nil {
		followSecuritySchemeRefs(doc.Components.SecuritySchemes, retained)
	}
	_, ok := retained[name]
	return ok
}

func retainedOperationSchemeNames(doc *openapi3.T) map[string]struct{} {
	names := map[string]struct{}{}
	if doc == nil || doc.Paths == nil {
		return names
	}
	c := retainedSchemeCollector{
		names:         names,
		seenPathItems: map[*openapi3.PathItem]struct{}{},
		seenCallbacks: map[*openapi3.Callback]struct{}{},
	}
	for _, item := range doc.Paths.Map() {
		c.walkPathItem(item)
	}
	return names
}

type retainedSchemeCollector struct {
	names         map[string]struct{}
	seenPathItems map[*openapi3.PathItem]struct{}
	seenCallbacks map[*openapi3.Callback]struct{}
}

func (c *retainedSchemeCollector) walkPathItem(item *openapi3.PathItem) {
	if item == nil {
		return
	}
	if _, ok := c.seenPathItems[item]; ok {
		return
	}
	c.seenPathItems[item] = struct{}{}
	for _, op := range item.Operations() {
		c.walkOperation(op)
	}
}

func (c *retainedSchemeCollector) walkOperation(op *openapi3.Operation) {
	if op == nil {
		return
	}
	for _, cb := range op.Callbacks {
		c.walkCallbackRef(cb)
	}
	if op.Security == nil {
		return
	}
	for _, req := range *op.Security {
		for n := range req {
			if n != "" {
				c.names[n] = struct{}{}
			}
		}
	}
}

func (c *retainedSchemeCollector) walkCallbackRef(ref *openapi3.CallbackRef) {
	if ref == nil {
		return
	}
	c.walkCallback(ref.Value)
}

func (c *retainedSchemeCollector) walkCallback(cb *openapi3.Callback) {
	if cb == nil {
		return
	}
	if _, ok := c.seenCallbacks[cb]; ok {
		return
	}
	c.seenCallbacks[cb] = struct{}{}
	for _, item := range cb.Map() {
		c.walkPathItem(item)
	}
}

func followSecuritySchemeRefs(schemes openapi3.SecuritySchemes, used map[string]struct{}, stopAt ...openapi3.SecuritySchemes) {
	if len(schemes) == 0 || used == nil {
		return
	}
	var primary openapi3.SecuritySchemes
	if len(stopAt) > 0 {
		primary = stopAt[0]
	}
	inPrimary := func(name string) bool {
		if primary == nil {
			return false
		}
		_, ok := primary[name]
		return ok
	}
	queue := make([]string, 0, len(used))
	for name := range used {
		queue = append(queue, name)
	}
	seenNames := map[string]struct{}{}
	seenRefs := map[string]struct{}{}
	var followRef func(ref string)
	followRef = func(ref string) {
		if ref == "" {
			return
		}
		if _, ok := seenRefs[ref]; ok {
			return
		}
		seenRefs[ref] = struct{}{}
		owner, extra := securitySchemeRefParts(ref)
		if owner == "" {
			return
		}
		if _, ok := used[owner]; !ok {
			used[owner] = struct{}{}
			if !inPrimary(owner) {
				queue = append(queue, owner)
			}
		}
		// A primary-owned scheme stops alias-chain expansion so a compatible
		// inline replacement does not pull unused secondary dependencies. A
		// retained fragment pointer (container/x-auth) still has to follow
		// nested $refs inside that fragment, even when the owner is in
		// primary. An unresolved $ref alias is walked only when the two
		// aliases do not resolve to compatible values, so fragment chains
		// still receive conflict checking.
		if inPrimary(owner) && len(extra) == 0 {
			if unresolvedSecuritySchemeRef(primary[owner]) {
				if s, ok := schemes[owner]; ok && unresolvedSecuritySchemeRef(s) &&
					!securitySchemeResolvedValuesCompatible(primary[owner], s, primary, schemes) {
					followRef(s.Ref)
				}
			}
			return
		}
		if len(extra) == 0 {
			return
		}
		s, ok := schemes[owner]
		if !ok || s == nil {
			return
		}
		for _, nested := range securitySchemeRefsAt(s, extra) {
			followRef(nested)
		}
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, ok := seenNames[name]; ok {
			continue
		}
		seenNames[name] = struct{}{}
		s, ok := schemes[name]
		if !ok || s == nil || s.Ref == "" {
			continue
		}
		if inPrimary(name) && !unresolvedSecuritySchemeRef(primary[name]) {
			continue
		}
		if inPrimary(name) && !unresolvedSecuritySchemeRef(s) {
			continue
		}
		if inPrimary(name) && securitySchemeResolvedValuesCompatible(primary[name], s, primary, schemes) {
			continue
		}
		followRef(s.Ref)
	}
}

func unresolvedSecuritySchemeRef(s *openapi3.SecuritySchemeRef) bool {
	return s != nil && s.Value == nil && s.Ref != ""
}
