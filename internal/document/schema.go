package document

import (
	"bytes"
	"embed"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Family is a specification family: one kind of document, with a schema of its
// own.
type Family string

// The families this package holds a schema for.
const (
	Component Family = "component"
	Blueprint Family = "blueprint"
	Listing   Family = "listing"
	Agent     Family = "agent"
	Project   Family = "project"
)

// schemas holds each family's schema, compiled on first use. To add a family,
// copy its schema from the pack in contracts/vendor/specifications/ to schemas/
// and add its name here: the tests then run its conformance corpus.
var schemas = map[Family]func() (*familySchema, error){
	Component: schemaOf(Component),
	Blueprint: schemaOf(Blueprint),
	Listing:   schemaOf(Listing),
	Agent:     schemaOf(Agent),
	Project:   schemaOf(Project),
}

//go:embed schemas/*.schema.json
var schemaFiles embed.FS

// Families lists the families this package can check, in alphabetical order.
func Families() []Family {
	families := make([]Family, 0, len(schemas))
	for family := range schemas {
		families = append(families, family)
	}

	slices.Sort(families)

	return families
}

type familySchema struct {
	*jsonschema.Schema

	// release names the schema's release, such as "the component format in
	// specifications v2.21.0".
	release string
	source  map[string]any
}

// keywords returns the subschema a validation error came from, given its URL.
func (s *familySchema) keywords(location string) map[string]any {
	_, pointer, _ := strings.Cut(location, "#")

	var found any = s.source

	for _, token := range splitPointer(pointer) {
		if unescaped, err := url.PathUnescape(token); err == nil {
			token = unescaped
		}

		switch parent := found.(type) {
		case map[string]any:
			found = parent[token]
		case []any:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || index >= len(parent) {
				return nil
			}

			found = parent[index]
		default:
			return nil
		}
	}

	keywords, isObject := found.(map[string]any)
	if !isObject {
		return nil
	}

	return keywords
}

func schemaOf(family Family) func() (*familySchema, error) {
	return sync.OnceValues(func() (*familySchema, error) {
		return compileSchema(family)
	})
}

func compileSchema(family Family) (*familySchema, error) {
	raw, err := schemaFiles.ReadFile("schemas/" + string(family) + ".schema.json")
	if err != nil {
		return nil, clierrors.Errorf("read the %s schema: %w", family, err)
	}

	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, clierrors.Errorf("parse the %s schema: %w", family, err)
	}

	source, isObject := schema.(map[string]any)
	if !isObject {
		return nil, clierrors.Errorf("the %s schema is not an object", family)
	}

	location, hasID := source["$id"].(string)
	if !hasID {
		return nil, clierrors.Errorf("the %s schema has no $id", family)
	}

	compiler := jsonschema.NewCompiler()
	compiler.UseRegexpEngine(CompilePattern)

	for _, vocabulary := range vocabularies {
		compiler.RegisterVocabulary(vocabulary)
	}

	compiler.AssertVocabs()

	if err = compiler.AddResource(location, schema); err != nil {
		return nil, clierrors.Errorf("load the %s schema: %w", family, err)
	}

	compiled, err := compiler.Compile(location)
	if err != nil {
		return nil, clierrors.Errorf("compile the %s schema: %w", family, err)
	}

	return &familySchema{Schema: compiled, release: releaseOf(family, location), source: source}, nil
}

// releaseOf reads the release from a schema's $id, which is
// https://specifications.musher.dev/releases/v<version>/<family>/<family>.schema.json.
// The version is that of all the specifications, not the family's own.
func releaseOf(family Family, location string) string {
	_, path, _ := strings.Cut(location, "/releases/")
	version, _, _ := strings.Cut(path, "/")

	return "the " + string(family) + " format in specifications " + version
}
