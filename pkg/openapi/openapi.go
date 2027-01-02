// Package openapi turns extracted HTTP routes into OpenAPI 3.0.3 or 3.1.1
// documents and merges them with existing specs while preserving hand-edited fields.
package openapi

import (
	"fmt"
	"strings"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/getkin/kin-openapi/openapi3"
)

// GenerateOptions controls extraction, merge, route include/exclude
// filtering, and the operation cap. MaxOperations 0 means unlimited
// (backwards compatible with Generate).
//
// The operation cap limits operations generated from source in this run
// after IncludeRoutes / ExcludeRoutes filtering. Operations preserved from
// a base document by MergePreserving are retained as-is and are not
// refreshed; they do not count against the cap.
type GenerateOptions struct {
	Extract       extract.Options
	BaseFilename  string
	MaxOperations int
	// OpenAPIVersion is the canonical version to emit ("3.0.3" or "3.1.1").
	// Empty keeps 3.0.3, except that an unspecified version will follow a
	// 3.1.x base document (emitting 3.1.1) so re-running update does not
	// silently downgrade it.
	OpenAPIVersion string
	// IncludeRoutes keeps only operations matching at least one pattern.
	// Each pattern is PATH (any method) or "METHOD PATH". Empty means no
	// include filter. Applied to extracted routes before MaxOperations, to
	// each operation's canonical path after deduplication, to original
	// base paths for base-only operations, and to the merged document.
	// When merging, extracted routes also match equivalent base path keys,
	// and after deduplication each operation is also matched against its
	// original source path. Fresh generation without a base matches the
	// canonical stored path only.
	IncludeRoutes []string
	// ExcludeRoutes drops operations matching any pattern. Exclude wins
	// over IncludeRoutes. Empty means no exclude filter. Applied to
	// extracted routes before MaxOperations, to each operation's canonical
	// path after deduplication, to original base paths for base-only
	// operations, and to the merged document.
	// When merging, extracted routes also match equivalent base path keys,
	// and after deduplication each operation is also matched against its
	// original source path. Fresh generation without a base matches the
	// canonical stored path only.
	ExcludeRoutes []string
}

// GenerateResult is the document produced by GenerateWithOptions plus cap and
// merge metadata.
//
// TotalOperations is the number of unique valid operations detected from
// source after include/exclude filtering. EmittedOperations is the number
// generated from source this run (after the cap). Truncated is true when
// some remaining source operations were not regenerated because of the cap.
//
// After a merge, DocumentOperations is the number of operations in the final
// document, which can exceed EmittedOperations when base-only operations are
// retained. RetainedOperations counts operations carried over from the base
// and not regenerated this run. RefreshedOperations counts operations that
// existed in the base and were regenerated from source this run.
type GenerateResult struct {
	Document            *openapi3.T
	TotalOperations     int
	EmittedOperations   int
	Truncated           bool
	DocumentOperations  int
	RetainedOperations  int
	RefreshedOperations int
	Warnings            []string
	// sourcePathRemaps maps each emitted operation's original extracted
	// path onto the canonical document path it was stored under. Post-merge
	// include/exclude remaps are built from document path keys, so these
	// spellings have to be carried separately when templates collapse.
	sourcePathRemaps map[string]string
}

// Generate extracts routes from sourceDirs and returns an OpenAPI document.
// If baseFilename is not empty, hand-edited fields from that document are kept.
// Operation emission is unlimited (MaxOperations: 0).
func Generate(sourceDirs []string, opts extract.Options, baseFilename string) (*openapi3.T, error) {
	res, err := GenerateWithOptions(sourceDirs, GenerateOptions{
		Extract:      opts,
		BaseFilename: baseFilename,
	})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// GenerateWithOptions extracts routes and optionally caps the number of
// operations generated from source this run. Cap application happens after
// route include/exclude filtering, route sorting, and canonical path
// deduplication. IncludeRoutes and ExcludeRoutes are validated before
// extraction so invalid patterns fail without writing output. After a
// merge, filters are applied to original base paths for base-only
// operations and again to the merged document. Equivalent templates match
// include/exclude against both the stored path key and dropped keys so a
// pattern written for either name still applies. When merging with a base,
// the base is opened before fromSpec so pre-merge source filtering can
// match each route against its own path and the equivalent base path.
// After deduplication, each operation is also matched against its original
// source spelling, and those spellings are carried into the post-merge
// filter. Operations preserved from a base document by the merge are
// retained and not refreshed unless a filter drops them.
func GenerateWithOptions(sourceDirs []string, opts GenerateOptions) (GenerateResult, error) {
	target, specified, err := ParseOpenAPIVersion(opts.OpenAPIVersion)
	if err != nil {
		return GenerateResult{}, err
	}
	include, err := compileRoutePatterns(opts.IncludeRoutes)
	if err != nil {
		return GenerateResult{}, err
	}
	exclude, err := compileRoutePatterns(opts.ExcludeRoutes)
	if err != nil {
		return GenerateResult{}, err
	}
	spec, err := extract.Extract(sourceDirs, opts.Extract)
	if err != nil {
		return GenerateResult{}, err
	}
	var base *openapi3.T
	if opts.BaseFilename != "" {
		base, err = OpenDocument(opts.BaseFilename)
		if err != nil {
			return GenerateResult{}, fmt.Errorf("opening base document: %w", err)
		}
	}
	var baseByShape map[string][]string
	if base != nil && (len(include) > 0 || len(exclude) > 0) {
		baseByShape = basePathKeysByShape(base)
		if baseByShape == nil {
			baseByShape = map[string][]string{}
		}
	}
	res := fromSpec(spec, opts.MaxOperations, include, exclude, baseByShape)
	if base != nil {
		generated := res.Document
		mergeBase, droppedBase := filterBaseOnlyOperations(base, generated, include, exclude)
		res.Document = MergePreserving(mergeBase, generated)
		remaps := droppedPathKeyRemaps(mergeBase.Paths, generated.Paths, res.Document.Paths)
		remaps = withSourcePathRemaps(remaps, res.sourcePathRemaps, res.Document.Paths)
		droppedMerged := filterDocumentPathsRemapped(res.Document, include, exclude, remaps)
		if droppedBase || droppedMerged {
			pruneUnusedSchemas(res.Document)
		}
		reconcileMergeMetadata(&res, base, generated)
	}
	baseOpenAPI := ""
	if base != nil {
		baseOpenAPI = base.OpenAPI
	}
	target = resolveOpenAPIVersion(target, specified, baseOpenAPI)
	if shouldConvertDocument(target, baseOpenAPI) {
		res.Document = convertDocument(res.Document, target)
	} else if res.Document != nil {
		res.Document.OpenAPI = target
	}
	// convertDocument copies operations. Re-run so a converted 3.1.1
	// document cannot skip the post-pass; the pass is idempotent.
	ensureUniqueOperationIDs(res.Document)
	return res, nil
}

func shouldConvertDocument(target, baseOpenAPI string) bool {
	if target == Version311 {
		return true
	}
	return isOpenAPI31x(baseOpenAPI)
}

func reconcileMergeMetadata(res *GenerateResult, base, generated *openapi3.T) {
	if res == nil {
		return
	}
	mergedKeys := operationIdentities(res.Document)
	genKeys := operationIdentities(generated)
	baseKeys := operationIdentities(base)
	res.DocumentOperations = len(mergedKeys)
	retained := 0
	refreshed := 0
	for k := range mergedKeys {
		_, inGen := genKeys[k]
		_, inBase := baseKeys[k]
		if inBase && !inGen {
			retained++
		}
		if inBase && inGen {
			refreshed++
		}
	}
	res.RetainedOperations = retained
	res.RefreshedOperations = refreshed
}

func operationIdentities(doc *openapi3.T) map[string]struct{} {
	out := make(map[string]struct{})
	if doc == nil || doc.Paths == nil {
		return out
	}
	for path, item := range doc.Paths.Map() {
		if item == nil {
			continue
		}
		shape := templatedPathShape(path)
		for method := range item.Operations() {
			out[shape+"\x00"+strings.ToUpper(method)] = struct{}{}
		}
	}
	return out
}

// GenerateFile extracts routes and writes the OpenAPI document to outputFilename.
// Operation emission is unlimited (MaxOperations: 0).
func GenerateFile(sourceDirs []string, opts extract.Options, baseFilename, outputFilename string) (*openapi3.T, error) {
	res, err := GenerateFileWithOptions(sourceDirs, GenerateOptions{
		Extract:      opts,
		BaseFilename: baseFilename,
	}, outputFilename)
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// GenerateFileWithOptions extracts routes, optionally caps operations, and
// writes the OpenAPI document to outputFilename.
func GenerateFileWithOptions(sourceDirs []string, opts GenerateOptions, outputFilename string) (GenerateResult, error) {
	res, err := GenerateWithOptions(sourceDirs, opts)
	if err != nil {
		return GenerateResult{}, err
	}
	if err := WriteDocument(res.Document, outputFilename); err != nil {
		return GenerateResult{}, err
	}
	return res, nil
}
