package workflow

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/document"
)

// locator says where a user wrote the value at a JSON Pointer of a document.
// It reports false when nothing they wrote explains it.
type locator interface {
	lookup(pointer string) (string, bool)
}

// writtenAt is the locator of a project's document: the file, line and column
// of the value, or of the nearest one above it that the file holds.
type writtenAt struct {
	source *document.Document
}

func (w writtenAt) lookup(pointer string) (string, bool) {
	place := w.source.Position(pointer)

	at := filepath.ToSlash(w.source.File()) + ":" + strconv.Itoa(place.Line) + ":" + strconv.Itoa(place.Column)
	if pointer != "" {
		at += " " + pointer
	}

	return at, true
}

// deployPlan is what one deploy publishes: component documents, and the
// blueprint that runs them. A musher.yaml and a project both become one, so
// they share every rule about revisions.
type deployPlan struct {
	// slug is the blueprint's.
	slug       string
	components []*componentPlan
	// blueprint renders the blueprint at revision, pinning the component
	// revisions in published, which are keyed by component slug.
	blueprint       func(revision int, published map[string]*ensured, profile string) any
	blueprintSource locator
	// project is true when the documents are a project's own.
	project bool
	// parameters are values to submit with the deployment. They can be secret,
	// so they go into no message and no document.
	parameters map[string]any
}

// componentPlan is one component document a deploy publishes.
type componentPlan struct {
	slug   string
	source locator
	render func(revision int) any
	// image is what the component runs, or "" when it runs no image, or one
	// the platform builds.
	image string
	// built is true when this run built the image, so its tag is generated and
	// only the digest says what runs.
	built bool
}

// plan is a compiled musher.yaml as a deployPlan.
func (c *compiled) plan() *deployPlan {
	return &deployPlan{
		slug: c.slug,
		components: []*componentPlan{{
			slug:   c.slug,
			source: c.componentSource,
			render: func(revision int) any { return c.component(revision) },
			image:  strings.TrimSpace(c.input.Image),
		}},
		blueprint: func(revision int, published map[string]*ensured, profile string) any {
			component := published[c.slug]

			return c.blueprint(revision, component.id, component.revision, profile)
		},
		blueprintSource: c.blueprintSource,
	}
}

// pinned says whether every image the plan runs is pinned by digest, so that
// there is no tag to resolve again.
func (p *deployPlan) pinned() bool {
	for _, component := range p.components {
		if !deployspec.IsDigestPinned(component.image) {
			return false
		}
	}

	return len(p.components) > 0
}
