package extract_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/EndpointElf/EndpointElf/pkg/extract"
	"github.com/stretchr/testify/require"
)

func TestExtract_GoKitEndpointResponseTypes(t *testing.T) {
	spec := mustExtract(t, "gokit/basic", extract.Options{Engine: "auto"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /item")
	require.Contains(t, got, "GET /ptr")
	require.Contains(t, got, "GET /anon")
	require.Contains(t, got, "GET /factory")
	require.Contains(t, got, "GET /errpath")
	require.Contains(t, got, "GET /nil")
	require.Contains(t, got, "GET /text")
	require.Contains(t, got, "GET /mapped")
	require.Contains(t, got, "GET /returned")
	require.Contains(t, got, "GET /wrapped")
	require.Contains(t, got, "GET /dual")
	require.Contains(t, got, "GET /bang")
	require.Contains(t, got, "GET /plain")
	require.Contains(t, got, "GET /gorilla-item")
	require.Contains(t, got, "GET /gorilla-wrap")

	item := responseByStatus(got["GET /item"], http.StatusOK)
	require.NotNil(t, item)
	require.NotNil(t, item.Body)
	require.Equal(t, "application/json", item.Body.ContentType)
	itemSch := resolveSchema(spec, item.Body.Schema)
	require.NotNil(t, itemSch)
	require.Equal(t, "object", itemSch.Type)
	require.True(t, hasProp(itemSch, "item"))
	require.True(t, hasProp(itemSch, "error"))
	require.Contains(t, spec.Schemas, "Item")

	ptr := responseByStatus(got["GET /ptr"], http.StatusOK)
	require.NotNil(t, ptr)
	require.NotNil(t, ptr.Body)
	ptrSch := resolveSchema(spec, ptr.Body.Schema)
	require.NotNil(t, ptrSch)
	require.True(t, hasProp(ptrSch, "id"))
	require.NotNil(t, ptr.Body.Schema)
	require.False(t, ptr.Body.Schema.Nullable)

	anon := responseByStatus(got["GET /anon"], http.StatusOK)
	require.NotNil(t, anon)
	require.NotNil(t, anon.Body)
	anonSch := resolveSchema(spec, anon.Body.Schema)
	require.NotNil(t, anonSch)
	require.Equal(t, "object", anonSch.Type)
	require.True(t, hasProp(anonSch, "ok"))

	factory := responseByStatus(got["GET /factory"], http.StatusOK)
	require.NotNil(t, factory)
	require.NotNil(t, factory.Body)
	factorySch := resolveSchema(spec, factory.Body.Schema)
	require.NotNil(t, factorySch)
	require.True(t, hasProp(factorySch, "item"))
	require.True(t, hasProp(factorySch, "error"))

	errpath := responseByStatus(got["GET /errpath"], http.StatusOK)
	require.NotNil(t, errpath)
	require.NotNil(t, errpath.Body)
	errSch := resolveSchema(spec, errpath.Body.Schema)
	require.NotNil(t, errSch)
	require.True(t, hasProp(errSch, "item"))
	require.True(t, hasProp(errSch, "error"))

	nilOK := responseByStatus(got["GET /nil"], http.StatusOK)
	require.NotNil(t, nilOK)
	if nilOK.Body != nil && nilOK.Body.Schema != nil {
		require.True(t, nilOK.Body.Schema.Ref == "" && (nilOK.Body.Schema.Type == "object" || nilOK.Body.Schema.Type == ""))
		require.Empty(t, nilOK.Body.Schema.Properties)
	}

	text := responseByStatus(got["GET /text"], http.StatusOK)
	require.NotNil(t, text)
	require.NotNil(t, text.Body)
	require.Equal(t, "text/plain", text.Body.ContentType)
	require.NotNil(t, text.Body.Schema)
	require.Equal(t, "string", text.Body.Schema.Type)
	require.True(t, hasRespHeader(text, "Content-Type"))

	mapped := responseByStatus(got["GET /mapped"], http.StatusOK)
	require.NotNil(t, mapped)
	require.NotNil(t, mapped.Body)
	mappedSch := resolveSchema(spec, mapped.Body.Schema)
	require.NotNil(t, mappedSch)
	require.False(t, hasProp(mappedSch, "item"), "encoder wraps the endpoint response; item must not appear at the root")
	require.False(t, hasProp(mappedSch, "error"), "encoder wraps the endpoint response; error must not appear at the root")
	if hasProp(mappedSch, "wrapped") {
		wrapped := propSchema(mappedSch, "wrapped")
		require.NotNil(t, wrapped)
		wsch := resolveSchema(spec, wrapped)
		require.NotNil(t, wsch)
		require.True(t, hasProp(wsch, "item"))
		require.True(t, hasProp(wsch, "error"))
	} else {
		require.Equal(t, "object", mappedSch.Type)
		require.NotNil(t, mappedSch.Additional)
	}

	plain := responseByStatus(got["GET /plain"], http.StatusOK)
	require.NotNil(t, plain)
	require.NotNil(t, plain.Body)
	require.NotNil(t, plain.Body.Schema)
	require.Equal(t, "object", plain.Body.Schema.Type)
	require.Empty(t, plain.Body.Schema.Ref)
	require.NotNil(t, plain.Body.Schema.Additional)

	returned := responseByStatus(got["GET /returned"], http.StatusOK)
	require.NotNil(t, returned)
	require.NotNil(t, returned.Body)
	returnedSch := resolveSchema(spec, returned.Body.Schema)
	require.NotNil(t, returnedSch)
	require.True(t, hasProp(returnedSch, "item"))
	require.True(t, hasProp(returnedSch, "error"))

	assertNoLeakedGoKitSchema(t, spec, got["GET /wrapped"])
	assertNoLeakedGoKitSchema(t, spec, got["GET /gorilla-wrap"])

	gorillaItem := responseByStatus(got["GET /gorilla-item"], http.StatusOK)
	require.NotNil(t, gorillaItem)
	require.NotNil(t, gorillaItem.Body)
	require.Equal(t, extract.FrameworkGorilla, got["GET /gorilla-item"].Framework)
	gorillaSch := resolveSchema(spec, gorillaItem.Body.Schema)
	require.NotNil(t, gorillaSch)
	require.True(t, hasProp(gorillaSch, "item"))
	require.True(t, hasProp(gorillaSch, "error"))

	dual := responseByStatus(got["GET /dual"], http.StatusOK)
	require.NotNil(t, dual)
	require.NotNil(t, dual.Body)
	require.NotNil(t, dual.Body.Schema)
	require.Empty(t, dual.Body.Schema.OneOf)
	require.Len(t, dual.Body.Schema.AnyOf, 2)
	dualNames := anyOfRefNames(dual.Body.Schema)
	require.Contains(t, dualNames, "alphaResponse")
	require.Contains(t, dualNames, "betaResponse")
	require.Contains(t, spec.Schemas, "alphaResponse")
	require.Contains(t, spec.Schemas, "betaResponse")

	bang := responseByStatus(got["GET /bang"], http.StatusOK)
	require.NotNil(t, bang)
	require.NotNil(t, bang.Body)
	bangSch := resolveSchema(spec, bang.Body.Schema)
	require.NotNil(t, bangSch)
	require.True(t, hasProp(bangSch, "ok"))

	require.Contains(t, got, "GET /cycle")
	cycle := responseByStatus(got["GET /cycle"], http.StatusOK)
	require.NotNil(t, cycle)
	if cycle.Body != nil && cycle.Body.Schema != nil {
		cycleSch := resolveSchema(spec, cycle.Body.Schema)
		require.NotNil(t, cycleSch)
		require.False(t, hasProp(cycleSch, "item") && hasProp(cycleSch, "error"))
	}

	require.Contains(t, got, "GET /helperarg")
	helper := responseByStatus(got["GET /helperarg"], http.StatusOK)
	require.NotNil(t, helper)
	require.NotNil(t, helper.Body)
	helperSch := resolveSchema(spec, helper.Body.Schema)
	require.NotNil(t, helperSch)
	require.True(t, hasProp(helperSch, "item"))
	require.True(t, hasProp(helperSch, "error"))

	require.Contains(t, got, "GET /factorybranch")
	branch := responseByStatus(got["GET /factorybranch"], http.StatusOK)
	require.NotNil(t, branch)
	require.NotNil(t, branch.Body)
	require.NotNil(t, branch.Body.Schema)
	branchNames := anyOfRefNames(branch.Body.Schema)
	require.Contains(t, branchNames, "alphaResponse")
	require.Contains(t, branchNames, "betaResponse")

	require.Contains(t, got, "GET /factoryhelper")
	assertAnyOfAlphaBeta(t, spec, got["GET /factoryhelper"])

	assertAnyOfAlphaBeta(t, spec, got["GET /noterr"])
	assertAnyOfAlphaBeta(t, spec, got["GET /nilreq"])
	assertAnyOfAlphaBeta(t, spec, got["GET /errvar"])
	assertAnyOfAlphaBeta(t, spec, got["GET /okreassign"])
	assertAnyOfAlphaBeta(t, spec, got["GET /okifreassign"])
	assertAnyOfAlphaBeta(t, spec, got["GET /okswitchreassign"])

	require.Contains(t, got, "GET /sameshape")
	same := responseByStatus(got["GET /sameshape"], http.StatusOK)
	require.NotNil(t, same)
	require.NotNil(t, same.Body)
	require.NotNil(t, same.Body.Schema)
	require.Empty(t, same.Body.Schema.AnyOf)
	require.Empty(t, same.Body.Schema.OneOf)
	sameSch := resolveSchema(spec, same.Body.Schema)
	require.NotNil(t, sameSch)
	require.True(t, hasProp(sameSch, "value"))

	require.Contains(t, got, "GET /diffshape")
	diff := responseByStatus(got["GET /diffshape"], http.StatusOK)
	require.NotNil(t, diff)
	require.NotNil(t, diff.Body)
	require.NotNil(t, diff.Body.Schema)
	require.Len(t, diff.Body.Schema.AnyOf, 2)
	diffNames := anyOfRefNames(diff.Body.Schema)
	require.Contains(t, diffNames, "coalesceA")
	require.Contains(t, diffNames, "coalesceB")
	require.Contains(t, spec.Schemas, "coalesceA")
	require.Contains(t, spec.Schemas, "coalesceB")

	require.Contains(t, got, "GET /discard")
	discard := responseByStatus(got["GET /discard"], http.StatusOK)
	require.NotNil(t, discard)
	require.NotNil(t, discard.Body)
	require.Equal(t, "application/json", discard.Body.ContentType)
	discardSch := resolveSchema(spec, discard.Body.Schema)
	require.NotNil(t, discardSch)
	require.NotEqual(t, "string", discardSch.Type)
	require.True(t, hasProp(discardSch, "n"))

	require.Contains(t, got, "GET /fieldcopy")
	fieldcopy := responseByStatus(got["GET /fieldcopy"], http.StatusOK)
	require.NotNil(t, fieldcopy)
	encodedKeys := fieldCopyEncodedPropertyNames(t)
	require.Contains(t, encodedKeys, "Item")
	require.NotContains(t, encodedKeys, "item")
	require.NotNil(t, fieldcopy.Body)
	require.NotNil(t, fieldcopy.Body.Schema)
	fieldSch := resolveSchema(spec, fieldcopy.Body.Schema)
	require.NotNil(t, fieldSch)
	for _, name := range schemaPropNames(fieldSch) {
		require.Contains(t, encodedKeys, name, "documented property %q is not written by encodeFieldCopy", name)
	}
	require.False(t, hasProp(fieldSch, "item"), "encodeFieldCopy writes Go field name Item, not json tag item")

	require.Contains(t, got, "GET /reflectlog")
	rlog := responseByStatus(got["GET /reflectlog"], http.StatusOK)
	require.NotNil(t, rlog)
	require.NotNil(t, rlog.Body)
	require.NotNil(t, rlog.Body.Schema)
	rsch := resolveSchema(spec, rlog.Body.Schema)
	require.NotNil(t, rsch)
	require.False(t, hasProp(rsch, "item"), "TypeOf without a field copy must not overlay the endpoint struct")
	require.False(t, hasProp(rsch, "error"), "TypeOf without a field copy must not overlay the endpoint struct")

	require.Contains(t, got, "GET /rawjsontag")
	rawTag := responseByStatus(got["GET /rawjsontag"], http.StatusOK)
	require.NotNil(t, rawTag)
	require.NotNil(t, rawTag.Body)
	require.NotNil(t, rawTag.Body.Schema)
	rawSch := resolveSchema(spec, rawTag.Body.Schema)
	require.NotNil(t, rawSch)
	require.False(t, hasProp(rawSch, "item"), "raw Tag.Get(\"json\") of json:\"item,omitempty\" must not overlay endpoint schema")
	require.False(t, hasProp(rawSch, "error"), "raw Tag.Get(\"json\") of json:\"error,omitempty\" must not overlay endpoint schema")

	require.Contains(t, got, "GET /dualwrite")
	dualWrite := responseByStatus(got["GET /dualwrite"], http.StatusOK)
	require.NotNil(t, dualWrite)
	require.NotNil(t, dualWrite.Body)
	require.NotNil(t, dualWrite.Body.Schema)
	dwSch := resolveSchema(spec, dualWrite.Body.Schema)
	require.NotNil(t, dwSch)
	require.False(t, hasProp(dwSch, "item"), "unknown map write on a 200 path must not overlay the endpoint schema")
	require.False(t, hasProp(dwSch, "error"), "unknown map write on a 200 path must not overlay the endpoint schema")

	require.Contains(t, got, "GET /errnilunknown")
	errNilUnknown := responseByStatus(got["GET /errnilunknown"], http.StatusOK)
	require.NotNil(t, errNilUnknown)
	require.NotNil(t, errNilUnknown.Body)
	require.NotNil(t, errNilUnknown.Body.Schema)
	enuSch := resolveSchema(spec, errNilUnknown.Body.Schema)
	require.NotNil(t, enuSch)
	require.False(t, hasProp(enuSch, "item"), "unknown map write on if err != nil without WriteHeader must not overlay")
	require.False(t, hasProp(enuSch, "error"), "unknown map write on if err != nil without WriteHeader must not overlay")

	require.Contains(t, got, "GET /lateheader")
	lateHeader := responseByStatus(got["GET /lateheader"], http.StatusOK)
	require.NotNil(t, lateHeader)
	require.NotNil(t, lateHeader.Body)
	require.NotNil(t, lateHeader.Body.Schema)
	lhSch := resolveSchema(spec, lateHeader.Body.Schema)
	require.NotNil(t, lhSch)
	require.False(t, hasProp(lhSch, "item"), "body write before WriteHeader is HTTP 200 and must not overlay")
	require.False(t, hasProp(lhSch, "error"), "body write before WriteHeader is HTTP 200 and must not overlay")

	require.Contains(t, got, "GET /inlinemap")
	inlineMap := responseByStatus(got["GET /inlinemap"], http.StatusOK)
	require.NotNil(t, inlineMap)
	require.NotNil(t, inlineMap.Body)
	require.NotNil(t, inlineMap.Body.Schema)
	imSch := resolveSchema(spec, inlineMap.Body.Schema)
	require.NotNil(t, imSch)
	require.False(t, hasProp(imSch, "item"), "inline map Encode on a 200 path must not overlay the endpoint schema")
	require.False(t, hasProp(imSch, "error"), "inline map Encode on a 200 path must not overlay the endpoint schema")

	require.Contains(t, got, "GET /achlike")
	assertItemSchema(t, spec, got["GET /achlike"])
	assertJSONErrorStatus(t, spec, got["GET /achlike"], http.StatusInternalServerError)

	assertItemSchema(t, spec, got["GET /re-a"])
	assertPtrSchema(t, spec, got["GET /re-b"])
	assertItemSchema(t, spec, got["GET /hold-a"])
	assertPtrSchema(t, spec, got["GET /hold-b"])
	assertItemSchema(t, spec, got["GET /pkg-a"])
	assertPtrSchema(t, spec, got["GET /pkg-b"])
}

func TestExtract_GoKitErrorStatuses(t *testing.T) {
	spec := mustExtract(t, "gokit/basic", extract.Options{Engine: "auto"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /enc-direct")
	direct := got["GET /enc-direct"]
	assertItemSchema(t, spec, direct)
	assertJSONErrorStatus(t, spec, direct, http.StatusBadRequest)
	require.False(t, hasStatus(direct, http.StatusNotFound))

	require.Contains(t, got, "GET /enc-spread")
	spread := got["GET /enc-spread"]
	assertItemSchema(t, spec, spread)
	assertJSONErrorStatuses(t, spec, spread, http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-param")
	param := got["GET /enc-param"]
	assertItemSchema(t, spec, param)
	assertJSONErrorStatuses(t, spec, param, http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusInternalServerError)

	require.Contains(t, got, "GET /errorer")
	errorer := got["GET /errorer"]
	assertItemSchema(t, spec, errorer)
	assertJSONErrorStatuses(t, spec, errorer, http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusInternalServerError)

	require.Contains(t, got, "GET /maybeok")
	maybe := got["GET /maybeok"]
	ok := responseByStatus(maybe, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	require.NotNil(t, ok.Body.Schema)
	okSch := resolveSchema(spec, ok.Body.Schema)
	require.NotNil(t, okSch)
	require.False(t, hasProp(okSch, "item"), "status helper that can return 200 must not overlay the endpoint struct")
	require.False(t, hasProp(okSch, "error"), "status helper that can return 200 must not overlay the endpoint struct")
	alt := responseByStatus(maybe, http.StatusInternalServerError)
	require.NotNil(t, alt)
	require.NotNil(t, alt.Body)
	altSch := resolveSchema(spec, alt.Body.Schema)
	require.NotNil(t, altSch)
	require.True(t, hasProp(altSch, "alt"))

	require.Contains(t, got, "GET /created-only")
	created := got["GET /created-only"]
	require.True(t, hasStatus(created, http.StatusCreated))
	require.False(t, hasStatus(created, http.StatusOK), "must not synthesize 200 when the encoder already recorded only 201")
	assertJSONErrorStatus(t, spec, created, http.StatusBadRequest)

	require.Contains(t, got, "GET /localcode")
	local := got["GET /localcode"]
	assertItemSchema(t, spec, local)
	assertJSONErrorStatus(t, spec, local, http.StatusInternalServerError)

	require.Contains(t, got, "GET /localmaybe")
	localMaybe := got["GET /localmaybe"]
	lmOK := responseByStatus(localMaybe, http.StatusOK)
	require.NotNil(t, lmOK)
	require.NotNil(t, lmOK.Body)
	lmSch := resolveSchema(spec, lmOK.Body.Schema)
	require.NotNil(t, lmSch)
	require.False(t, hasProp(lmSch, "item"), "ident aliasing a helper that can return 200 must not overlay")
	require.False(t, hasProp(lmSch, "error"), "ident aliasing a helper that can return 200 must not overlay")

	require.Contains(t, got, "GET /condassign")
	cond := got["GET /condassign"]
	condOK := responseByStatus(cond, http.StatusOK)
	require.NotNil(t, condOK)
	require.NotNil(t, condOK.Body)
	condSch := resolveSchema(spec, condOK.Body.Schema)
	require.NotNil(t, condSch)
	require.False(t, hasProp(condSch, "item"), "conditional non-dominating assign must not prove non-nil")
	require.False(t, hasProp(condSch, "error"), "conditional non-dominating assign must not prove non-nil")

	require.Contains(t, got, "GET /metrics-helper")
	metrics := got["GET /metrics-helper"]
	assertItemSchema(t, spec, metrics)
	require.False(t, hasStatus(metrics, http.StatusBadRequest), "success-path metrics helper must not add mapper statuses")
	require.False(t, hasStatus(metrics, http.StatusNotFound), "success-path metrics helper must not add mapper statuses")
	require.False(t, hasStatus(metrics, http.StatusRequestEntityTooLarge), "success-path metrics helper must not add mapper statuses")
}

func TestExtract_GoKitErrorReviewFixes(t *testing.T) {
	spec := mustExtract(t, "gokit/basic", extract.Options{Engine: "auto"})
	got := indexRoutes(spec)

	require.Contains(t, got, "GET /crossopt")
	cross := got["GET /crossopt"]
	assertItemSchema(t, spec, cross)
	assertJSONErrorStatus(t, spec, cross, http.StatusForbidden)

	require.Contains(t, got, "GET /enc-split")
	split := got["GET /enc-split"]
	msg404 := responseByStatus(split, http.StatusNotFound)
	require.NotNil(t, msg404)
	require.NotNil(t, msg404.Body)
	msgSch := resolveSchema(spec, msg404.Body.Schema)
	require.True(t, hasProp(msgSch, "message"), "404 body should keep the message schema")
	require.False(t, hasProp(msgSch, "error"), "404 must not inherit the 500 error schema")
	err500 := responseByStatus(split, http.StatusInternalServerError)
	require.NotNil(t, err500)
	require.NotNil(t, err500.Body)
	errSch := resolveSchema(spec, err500.Body.Schema)
	require.True(t, hasProp(errSch, "error"), "500 body should keep the error schema")
	require.False(t, hasProp(errSch, "message"), "500 must not inherit the 404 message schema")

	require.Contains(t, got, "GET /enc-altbody")
	alt := responseByStatus(got["GET /enc-altbody"], http.StatusBadGateway)
	require.NotNil(t, alt)
	require.NotNil(t, alt.Body)
	require.NotNil(t, alt.Body.Schema)
	require.True(t, oneOfHasProp(alt.Body.Schema, "alpha"))
	require.True(t, oneOfHasProp(alt.Body.Schema, "beta"))

	require.Contains(t, got, "GET /enc-builtin-append")
	assertJSONErrorStatus(t, spec, got["GET /enc-builtin-append"], http.StatusUnauthorized)

	require.Contains(t, got, "GET /enc-user-append")
	require.False(t, hasStatus(got["GET /enc-user-append"], http.StatusConflict), "user-defined append must not be treated as builtin")

	require.Contains(t, got, "GET /enc-typedmap")
	typed := responseByStatus(got["GET /enc-typedmap"], http.StatusUnprocessableEntity)
	require.NotNil(t, typed)
	require.NotNil(t, typed.Body)
	typedSch := resolveSchema(spec, typed.Body.Schema)
	require.NotNil(t, typedSch)
	require.Equal(t, "string", propType(typedSch, "error"))
	require.Equal(t, "boolean", propType(typedSch, "retryable"))

	require.Contains(t, got, "GET /enc-translate")
	tr := got["GET /enc-translate"]
	assertJSONErrorStatus(t, spec, tr, http.StatusNotFound)
	require.False(t, hasStatus(tr, http.StatusBadRequest), "translate(400) must not be unwrapped as 400")

	require.Contains(t, got, "GET /enc-assign-nil")
	assertJSONErrorStatuses(t, spec, got["GET /enc-assign-nil"], http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-unpaired")
	assertJSONErrorStatuses(t, spec, got["GET /enc-unpaired"], http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-loop-assign")
	assertJSONErrorStatuses(t, spec, got["GET /enc-loop-assign"], http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-false-and")
	assertJSONErrorStatuses(t, spec, got["GET /enc-false-and"], http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-false-or")
	falseOr := got["GET /enc-false-or"]
	assertJSONErrorStatus(t, spec, falseOr, http.StatusInternalServerError)
	require.False(t, hasStatus(falseOr, http.StatusBadRequest), "else of a false || proves both operands non-nil")

	require.Contains(t, got, "GET /enc-shadow")
	assertJSONErrorStatuses(t, spec, got["GET /enc-shadow"], http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-nobody")
	nobody := got["GET /enc-nobody"]
	resp413 := responseByStatus(nobody, http.StatusRequestEntityTooLarge)
	require.NotNil(t, resp413)
	require.Nil(t, resp413.Body)

	require.Contains(t, got, "GET /enc-body-then-status")
	assertAltBody502(t, got["GET /enc-body-then-status"])

	require.Contains(t, got, "GET /enc-status-then-body")
	assertAltBody502(t, got["GET /enc-status-then-body"])

	require.Contains(t, got, "GET /enc-status-alts-then-body")
	alts := got["GET /enc-status-alts-then-body"]
	shared404 := responseByStatus(alts, http.StatusNotFound)
	require.NotNil(t, shared404)
	require.NotNil(t, shared404.Body)
	require.True(t, hasProp(resolveSchema(spec, shared404.Body.Schema), "shared"), "404 must receive the shared body after status alternatives")
	shared500 := responseByStatus(alts, http.StatusInternalServerError)
	require.NotNil(t, shared500)
	require.NotNil(t, shared500.Body)
	require.True(t, hasProp(resolveSchema(spec, shared500.Body.Schema), "shared"), "500 must receive the shared body after status alternatives")

	require.Contains(t, got, "GET /enc-if-init")
	assertAltBody502(t, got["GET /enc-if-init"])

	require.Contains(t, got, "GET /enc-else-return")
	elseRet := got["GET /enc-else-return"]
	else404 := responseByStatus(elseRet, http.StatusNotFound)
	require.NotNil(t, else404)
	require.NotNil(t, else404.Body)
	else404Sch := resolveSchema(spec, else404.Body.Schema)
	require.True(t, hasProp(else404Sch, "message"), "404 body should keep the fall-through message schema")
	require.False(t, hasProp(else404Sch, "error"), "404 must not inherit the returning else error schema")
	else500 := responseByStatus(elseRet, http.StatusInternalServerError)
	require.NotNil(t, else500)
	require.NotNil(t, else500.Body)
	else500Sch := resolveSchema(spec, else500.Body.Schema)
	require.True(t, hasProp(else500Sch, "error"), "500 body should keep the else error schema")
	require.False(t, hasProp(else500Sch, "message"), "500 must not inherit the fall-through message schema")

	require.Contains(t, got, "GET /enc-cond-clear")
	condClear := got["GET /enc-cond-clear"]
	assertItemSchema(t, spec, condClear)
	assertJSONErrorStatuses(t, spec, condClear, http.StatusBadRequest, http.StatusInternalServerError)

	require.Contains(t, got, "GET /enc-repair-unpaired")
	assertJSONErrorStatuses(t, spec, got["GET /enc-repair-unpaired"], http.StatusBadRequest, http.StatusInternalServerError)
}

func TestExtract_GoKitSwitchCaseFollowups(t *testing.T) {
	spec := mustExtract(t, "gokit/basic", extract.Options{Engine: "auto"})
	got := indexRoutes(spec)

	t.Run("switch-gap-return", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-gap-return")
		assertGapBodies(t, spec, got["GET /enc-switch-gap-return"])
	})

	t.Run("nested-switch-gap", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-nested-switch-gap")
		assertGapBodies(t, spec, got["GET /enc-nested-switch-gap"])
	})

	t.Run("switch-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-break")
		switchBreak := got["GET /enc-switch-break"]
		assertItemSchema(t, spec, switchBreak)
		assertJSONErrorStatuses(t, spec, switchBreak, http.StatusBadRequest, http.StatusInternalServerError)
	})

	t.Run("switch-labeled-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-labeled-break")
		labeledBreak := got["GET /enc-switch-labeled-break"]
		assertItemSchema(t, spec, labeledBreak)
		assertJSONErrorStatuses(t, spec, labeledBreak, http.StatusBadRequest, http.StatusInternalServerError)
	})

	t.Run("switch-inner-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-inner-break")
		innerBreak := got["GET /enc-switch-inner-break"]
		assertJSONErrorStatuses(t, spec, innerBreak, http.StatusInternalServerError)
		require.False(t, hasStatus(innerBreak, http.StatusBadRequest), "unlabeled break inside inner loop/switch does not leave the outer switch")
	})

	t.Run("switch-nested-if-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-nested-if-break")
		nestedIfBreak := got["GET /enc-switch-nested-if-break"]
		assertItemSchema(t, spec, nestedIfBreak)
		assertJSONErrorStatuses(t, spec, nestedIfBreak, http.StatusBadRequest, http.StatusInternalServerError)
	})

	t.Run("switch-nested-if-labeled-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-nested-if-labeled-break")
		nestedIfLabeled := got["GET /enc-switch-nested-if-labeled-break"]
		assertItemSchema(t, spec, nestedIfLabeled)
		assertJSONErrorStatuses(t, spec, nestedIfLabeled, http.StatusBadRequest, http.StatusInternalServerError)
	})

	t.Run("switch-nested-switch-outer-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-nested-switch-outer-break")
		nestedSwitch := got["GET /enc-switch-nested-switch-outer-break"]
		assertItemSchema(t, spec, nestedSwitch)
		assertJSONErrorStatuses(t, spec, nestedSwitch, http.StatusBadRequest, http.StatusInternalServerError)
	})

	t.Run("switch-select-outer-break", func(t *testing.T) {
		require.Contains(t, got, "GET /enc-switch-select-outer-break")
		selectOuter := got["GET /enc-switch-select-outer-break"]
		assertItemSchema(t, spec, selectOuter)
		assertJSONErrorStatuses(t, spec, selectOuter, http.StatusBadRequest, http.StatusInternalServerError)
	})
}

func assertGapBodies(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	for _, tc := range []struct {
		code       int
		want, deny string
	}{
		{http.StatusNotFound, "message", "error"},
		{http.StatusInternalServerError, "error", "message"},
		{http.StatusBadGateway, "message", "error"},
	} {
		resp := responseByStatus(route, tc.code)
		require.NotNil(t, resp, "missing status %d", tc.code)
		require.NotNil(t, resp.Body, "status %d has no body", tc.code)
		sch := resolveSchema(spec, resp.Body.Schema)
		require.True(t, hasProp(sch, tc.want), "status %d should have %s", tc.code, tc.want)
		require.False(t, hasProp(sch, tc.deny), "status %d must not have %s", tc.code, tc.deny)
	}
}

func assertAltBody502(t *testing.T, route extract.Route) {
	t.Helper()
	alt := responseByStatus(route, http.StatusBadGateway)
	require.NotNil(t, alt)
	require.NotNil(t, alt.Body)
	require.NotNil(t, alt.Body.Schema)
	require.True(t, oneOfHasProp(alt.Body.Schema, "alpha"))
	require.True(t, oneOfHasProp(alt.Body.Schema, "beta"))
}

func oneOfHasProp(s *extract.Schema, name string) bool {
	if s == nil {
		return false
	}
	if hasProp(s, name) {
		return true
	}
	for _, p := range s.OneOf {
		if hasProp(p, name) {
			return true
		}
	}
	return false
}

func propType(s *extract.Schema, name string) string {
	ps := propSchema(s, name)
	if ps == nil {
		return ""
	}
	return ps.Type
}

func assertJSONErrorStatuses(t *testing.T, spec *extract.Spec, route extract.Route, codes ...int) {
	t.Helper()
	for _, code := range codes {
		assertJSONErrorStatus(t, spec, route, code)
	}
}

func assertJSONErrorStatus(t *testing.T, spec *extract.Spec, route extract.Route, code int) {
	t.Helper()
	resp := responseByStatus(route, code)
	require.NotNil(t, resp, "missing status %d on %s %s", code, route.Method, route.Path)
	require.Equal(t, extractStatusText(code), resp.Description)
	require.NotNil(t, resp.Body)
	require.Equal(t, "application/json", resp.Body.ContentType)
	sch := resolveSchema(spec, resp.Body.Schema)
	require.NotNil(t, sch)
	require.Equal(t, "object", sch.Type)
	require.True(t, hasProp(sch, "error"), "status %d body should have error property", code)
}

func extractStatusText(code int) string {
	if s := http.StatusText(code); s != "" {
		return s
	}
	return "Response"
}

func assertAnyOfAlphaBeta(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	resp := responseByStatus(route, http.StatusOK)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	require.NotNil(t, resp.Body.Schema)
	names := anyOfRefNames(resp.Body.Schema)
	require.Contains(t, names, "alphaResponse")
	require.Contains(t, names, "betaResponse")
}

func assertItemSchema(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	resp := responseByStatus(route, http.StatusOK)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	sch := resolveSchema(spec, resp.Body.Schema)
	require.NotNil(t, sch)
	require.True(t, hasProp(sch, "item"))
	require.True(t, hasProp(sch, "error"))
	require.False(t, hasProp(sch, "id"))
}

func assertPtrSchema(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	resp := responseByStatus(route, http.StatusOK)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Body)
	sch := resolveSchema(spec, resp.Body.Schema)
	require.NotNil(t, sch)
	require.True(t, hasProp(sch, "id"))
	require.False(t, hasProp(sch, "item"))
}

func assertNoLeakedGoKitSchema(t *testing.T, spec *extract.Spec, route extract.Route) {
	t.Helper()
	ok := responseByStatus(route, http.StatusOK)
	require.NotNil(t, ok)
	require.NotNil(t, ok.Body)
	sch := resolveSchema(spec, ok.Body.Schema)
	require.NotNil(t, sch)
	require.True(t, hasProp(sch, "ok"))
	require.False(t, hasProp(sch, "secret"))
	if ok.Body.Schema != nil {
		require.NotEqual(t, "leakedResponse", ok.Body.Schema.Ref)
	}
}

func anyOfRefNames(s *extract.Schema) []string {
	if s == nil {
		return nil
	}
	var names []string
	for _, o := range s.AnyOf {
		if o != nil && o.Ref != "" {
			names = append(names, o.Ref)
		}
	}
	return names
}

func schemaPropNames(s *extract.Schema) []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.Properties))
	for _, p := range s.Properties {
		names = append(names, p.Name)
	}
	return names
}

// fieldCopyEncodedPropertyNames mirrors testdata/gokit/basic encodeFieldCopy
// for itemResponse-shaped values (Go field names, plus "error" for non-nil errors).
func fieldCopyEncodedPropertyNames(t *testing.T) map[string]bool {
	t.Helper()
	type item struct {
		Name string `json:"name"`
	}
	type itemResponse struct {
		Item item  `json:"item"`
		Err  error `json:"error"`
	}
	keys := map[string]bool{}
	for _, response := range []interface{}{
		itemResponse{Item: item{Name: "x"}},
		itemResponse{Item: item{Name: "x"}, Err: errors.New("bad")},
	} {
		for k := range encodeFieldCopyKeys(t, response) {
			keys[k] = true
		}
	}
	return keys
}

func encodeFieldCopyKeys(t *testing.T, response interface{}) map[string]bool {
	t.Helper()
	v := reflect.ValueOf(response)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	out := make(map[string]interface{}, v.NumField())
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		value := v.Field(i).Interface()
		if err, ok := value.(error); ok {
			out["error"] = err.Error()
		} else {
			out[name] = value
		}
	}
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var got map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &got))
	keys := make(map[string]bool, len(got))
	for k := range got {
		keys[k] = true
	}
	return keys
}

func propSchema(s *extract.Schema, name string) *extract.Schema {
	if s == nil {
		return nil
	}
	for _, p := range s.Properties {
		if p.Name == name {
			return p.Schema
		}
	}
	return nil
}

func resolveSchema(spec *extract.Spec, s *extract.Schema) *extract.Schema {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		return spec.Schemas[s.Ref]
	}
	return s
}
