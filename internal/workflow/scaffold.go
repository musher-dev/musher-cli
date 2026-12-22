package workflow

import (
	"strings"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/client"
)

const (
	// DefaultServicePort is the port a SERVICE is assumed to listen on when
	// nobody says otherwise.
	DefaultServicePort = 8080
	// DefaultEndpointName names the endpoint a single port creates.
	DefaultEndpointName = "http"
)

// ScaffoldInput is what `musher init` asks about a new app: from flags and
// prompts, or from the form of the TUI.
type ScaffoldInput struct {
	// Kind is SERVICE, WORKER or JOB. Empty means SERVICE.
	Kind string
	// Port is the endpoint's target port. Zero writes no endpoint.
	Port int
	// Recipe is how the image is built. Its Repository is not used.
	Recipe build.Recipe
}

// scaffold writes the documents of a new app.
func scaffold(slug, repository string, input *ScaffoldInput) (*projectDocuments, error) {
	intent := &DeployInput{Name: slug, Kind: input.Kind}
	if input.Port > 0 {
		intent.Endpoints = map[string]DeployEndpoint{DefaultEndpointName: {TargetPort: input.Port}}
	}

	recipe := input.Recipe
	recipe.Repository = repository

	if recipe.Context == build.DefaultContext {
		recipe.Context = ""
	}

	return newProjectDocuments(intent, &recipe)
}

// separators are the characters that a directory name uses where a slug has a
// hyphen.
const separators = " _.-"

// SlugFromName turns a directory's name into a slug. It returns "" when the
// name does not say which slug is meant: one with other characters than ASCII
// letters, digits and separators, or one that starts with a digit.
func SlugFromName(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return strings.ContainsRune(separators, r) })

	slug := strings.Join(words, "-")
	if !slugPattern.MatchString(slug) {
		return ""
	}

	return slug
}

// isKind says whether a component can be scaffolded with a type.
func isKind(kind string) bool {
	switch kind {
	case client.ComponentTypeService, client.ComponentTypeWorker, client.ComponentTypeJob:
		return true
	default:
		return false
	}
}
