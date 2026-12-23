package router_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// The leak review of every public response (§14, T-R11.10), kept as a file:
// testdata/public_responses.golden lists, for each operation reachable without
// an access token, every status it answers, every header it declares and every
// field of every body. A field added to one of them changes this file, so it
// is read in a pull request before a stranger can read it. That a response
// holds no more than its schema is the strict server's to keep, which writes
// the generated type; what the values may give away is judged by the tests
// beside each operation (join_preview_test.go, login_failures_test.go,
// set_password_limits_test.go, server/tests/leads_flow_test.go). One schema is
// wider than what is sent: enrolledClass is the teacher's Class, and a student
// is sent it without the join code, the average or the class's own room
// (classes/http, ToAPIClass and class_list_test.go).

const errorEnvelopeRef = "#/components/schemas/ErrorResponse"

// fieldsOf lists ref's fields as dotted paths with their types, [] for an
// item of a list and {} for a value of a map.
func fieldsOf(ref *openapi3.SchemaRef, path string, inside []*openapi3.Schema) []string {
	schema := ref.Value
	if slices.Contains(inside, schema) {
		return []string{path + ": (as above)"}
	}
	inside = append(inside, schema)
	var out []string
	for _, parts := range []openapi3.SchemaRefs{schema.AllOf, schema.OneOf, schema.AnyOf} {
		for _, part := range parts {
			out = append(out, fieldsOf(part, path, inside)...)
		}
	}
	for name, property := range schema.Properties {
		out = append(out, fieldsOf(property, strings.TrimPrefix(path+"."+name, "."), inside)...)
	}
	if schema.Items != nil {
		out = append(out, fieldsOf(schema.Items, path+"[]", inside)...)
	}
	if schema.AdditionalProperties.Schema != nil {
		out = append(out, fieldsOf(schema.AdditionalProperties.Schema, path+"{}", inside)...)
	} else if schema.AdditionalProperties.Has != nil && *schema.AdditionalProperties.Has {
		out = append(out, path+"{}: anything")
	}
	if len(out) > 0 {
		return out
	}
	return []string{path + ": " + leafType(schema)}
}

func leafType(schema *openapi3.Schema) string {
	name := "anything"
	if schema.Type != nil {
		name = strings.Join(schema.Type.Slice(), " or ")
	}
	if schema.Format != "" {
		name += " (" + schema.Format + ")"
	}
	return name
}

func publicResponses(spec *openapi3.T) string {
	open := openPatterns(spec)
	var blocks []string
	eachOperation(spec, func(pattern string, op *openapi3.Operation) {
		if _, isOpen := open[pattern]; !isOpen {
			return
		}
		var lines []string
		for status, response := range op.Responses.Map() {
			for header := range response.Value.Headers {
				lines = append(lines, "  "+status+" header "+header)
			}
			if len(response.Value.Content) == 0 {
				lines = append(lines, "  "+status+" (no body)")
			}
			for mediaType, content := range response.Value.Content {
				if content.Schema.Ref == errorEnvelopeRef {
					lines = append(lines, "  "+status+" the error envelope")
					continue
				}
				for _, field := range fieldsOf(content.Schema, "", nil) {
					lines = append(lines, "  "+status+" "+mediaType+" "+strings.TrimPrefix(field, ": "))
				}
			}
		}
		slices.Sort(lines)
		blocks = append(blocks, pattern+"\n"+strings.Join(slices.Compact(lines), "\n"))
	})
	slices.Sort(blocks)
	envelope := fieldsOf(spec.Components.Schemas["ErrorResponse"], "", nil)
	slices.Sort(envelope)
	return "the error envelope\n  " + strings.Join(envelope, "\n  ") + "\n\n" + strings.Join(blocks, "\n\n") + "\n"
}

func TestWhatAStrangerCanReadIsPinned(t *testing.T) {
	assertGolden(t, "public_responses.golden", publicResponses(freshSpec(t)))
}

func TestAFieldAddedToAPublicResponseChangesThePin(t *testing.T) {
	spec := freshSpec(t)
	before := publicResponses(spec)
	receipt := spec.Components.Schemas["LeadReceipt"].Value
	receipt.Properties["phoneKnown"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
	diff := lineDiff(before, publicResponses(spec))
	if want := "+   202 application/json phoneKnown: boolean"; diff != want {
		t.Errorf("the pin's difference is %q, want %q", diff, want)
	}
}

// assertGolden compares got with testdata/name, or writes it with -update.
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v; run go test -run %s -update", err, t.Name())
	}
	if got != string(want) {
		t.Errorf("%s is out of date; if the change is intended, run go test -run %s -update and review the diff\n%s",
			golden, t.Name(), lineDiff(string(want), got))
	}
}
