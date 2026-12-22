package project

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/musher-dev/musher-cli/internal/document"
)

// PhaseSemantic is the phase of every rule in this package (core v2 §6).
const PhaseSemantic document.Phase = "semantic"

// Location is a place in another document that a diagnostic also concerns.
type Location struct {
	// Artifact is the other document's path in the item.
	Artifact string `json:"artifact"`
	Pointer  string `json:"path"`
}

// Diagnostic is a condition found in a document of an item.
type Diagnostic struct {
	document.Diagnostic

	Related []Location `json:"related,omitempty"`

	rule Rule
}

// Repeats says that the diagnostic adds nothing to those of the document it is
// related to: that one does not parse, or is not a valid component.
func (d *Diagnostic) Repeats() bool {
	return d.rule == RuleItemFiles || d.rule == RuleDependency
}

// Deferred is a rule that applies and could not be decided with what is here.
type Deferred struct {
	Rule    Rule   `json:"rule"`
	Pointer string `json:"path"`
	// Missing names what the rule needs, as <context>:<key>.
	Missing string `json:"missing"`
}

// missingRoot is what every rule about an item lacks for a document that is not
// one of an item's own (core v2 §4.1).
const missingRoot = "itemRoot"

// check decides the rules of one document that passed the structural phase.
type check struct {
	source *document.Document
	// item is nil for a document whose file name is not its family's: nothing
	// then says that the directory around it is its item.
	item      *item
	protocols map[string]*protocol
	found     []Diagnostic
	deferred  []Deferred
}

func (c *check) report(rule Rule, code document.Code, pointer, message string, related ...Location) {
	c.found = append(c.found, Diagnostic{
		Diagnostic: c.source.Diagnose(PhaseSemantic, code, pointer, message),
		Related:    related,
		rule:       rule,
	})
}

func (c *check) lack(rule Rule, pointer, missing string) {
	c.deferred = append(c.deferred, Deferred{Rule: rule, Pointer: pointer, Missing: missing})
}

// spec is a field of the document's spec, or nil.
func (c *check) spec(name string) any {
	return lookup(c.source.Value(), "spec", name)
}

func (c *check) run(family document.Family) error {
	// A component document is not an item document.
	if family == document.Component {
		c.component()

		return nil
	}

	if c.item == nil {
		c.lack(RuleItemName, "/metadata/slug", missingRoot)
	} else {
		c.itemName()
		c.itemFiles()
	}

	switch family {
	case document.Blueprint:
		return c.blueprint()
	case document.Listing:
		c.itemType()
		c.media()
	case document.Agent:
		c.agent()
		c.media()
	case document.Project:
		c.location()
		c.images()
	case document.Component:
	}

	return nil
}

func (c *check) itemName() {
	slug := lookup(c.source.Value(), "metadata", "slug")
	name, stated := c.item.name()

	if slug == any(name) {
		return
	}

	message := fmt.Sprintf("must be the name of the item's directory, %q", name)

	switch {
	case stated:
		message = "must be the project's slug, which " + ConfigFile + " states"
	case name == Directory:
		message = "has no project slug to match: " + ConfigFile + " is missing or states none that can be read"
	}

	c.report(RuleItemName, "ERR_SLUG_MISMATCH", "/metadata/slug", message)
}

func (c *check) itemFiles() {
	for _, file := range c.item.files {
		if file.source == nil {
			c.report(RuleItemFiles, document.CodeInvalidYAML, "", "a file of the item does not parse: "+file.path, Location{Artifact: file.path})
		}
	}
}

func (c *check) itemType() {
	const pointer = "/spec/itemType"

	component := c.spec("itemType") == "COMPONENT"

	if c.item == nil {
		c.lack(RuleItemType, pointer, missingRoot)

		if component {
			c.lack(RuleComponentCount, pointer, missingRoot)
		}

		return
	}

	holdsBlueprint := exists(filepath.Join(c.item.resolved, itemDocuments[document.Blueprint]))

	switch {
	case component && holdsBlueprint:
		c.report(RuleItemType, "ERR_ITEM_TYPE_MISMATCH", pointer, "must be BLUEPRINT: the item holds a blueprint.yaml")
	case !component && !holdsBlueprint:
		c.report(RuleItemType, "ERR_ITEM_TYPE_MISMATCH", pointer, "must be COMPONENT: the item holds no blueprint.yaml")
	}

	if count := len(c.item.components()); component && count != 1 {
		c.report(RuleComponentCount, "ERR_COMPONENT_COUNT", pointer,
			fmt.Sprintf("a COMPONENT item holds exactly one component document, and this one holds %d", count))
	}
}

func (c *check) location() {
	if c.item == nil {
		c.lack(RuleProjectLocation, "", missingRoot)

		return
	}

	if c.item.directory != Directory {
		c.report(RuleProjectLocation, "ERR_PROJECT_LOCATION", "", "a project's config must be in a directory named "+Directory)
	}
}

func (c *check) images() {
	images, _ := c.spec("images").(map[string]any) //nolint:errcheck // absent when there are none

	if c.item == nil {
		if len(images) > 0 {
			c.lack(RuleImageComponent, "/spec/images", missingRoot)
		}

		return
	}

	named := map[string]int{}
	for _, component := range c.item.components() {
		named[component.stem()]++
	}

	for _, key := range slices.Sorted(maps.Keys(images)) {
		pointer := document.Pointer("spec", "images", key)

		switch count := named[key]; count {
		case 0:
			c.report(RuleImageComponent, "ERR_INVALID_IMAGE_COMPONENT", pointer, "no component document of the project has this file name")
		case 1:
		default:
			c.report(RuleImageComponent, "ERR_INVALID_IMAGE_COMPONENT", pointer,
				fmt.Sprintf("%d component documents of the project share this file name", count))
		}
	}
}
