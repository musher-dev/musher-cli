package project

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/document"
)

// PhaseSemantic is the phase of every rule in this package (core v2 §6).
const PhaseSemantic document.Phase = "semantic"

// Rule is a requirement of the specifications, by its ID.
type Rule string

// The rules this package decides.
const (
	RuleItemName            Rule = "CORE-ITEM-001"
	RuleItemFiles           Rule = "CORE-ITEM-002"
	RuleUnusedComponent     Rule = "BP-ID-003"
	RuleReferenceExists     Rule = "BP-REF-004"
	RuleReferenceInside     Rule = "BP-REF-005"
	RuleItemType            Rule = "LIST-ITEM-001"
	RuleComponentCount      Rule = "LIST-ITEM-002"
	RuleMediaExists         Rule = "LIST-MEDIA-001"
	RuleMediaInside         Rule = "LIST-MEDIA-002"
	RuleScreenshotsDistinct Rule = "LIST-MEDIA-003"
	RuleMediaSize           Rule = "LIST-MEDIA-004"
	RuleProjectLocation     Rule = "PROJ-LOC-001"
	RuleImageComponent      Rule = "PROJ-IMG-002"
)

// The rules this package never decides, only defers: what they read is not in
// the item.
const (
	// rulePinnedContract needs the contract of a component in a catalog.
	rulePinnedContract Rule = "BP-REF-002"
	// ruleFinishedComponent needs the image a build has yet to make.
	ruleFinishedComponent Rule = "BP-REF-003"
)

var codes = map[Rule]document.Code{
	RuleItemName:            "ERR_SLUG_MISMATCH",
	RuleItemFiles:           document.CodeInvalidYAML,
	RuleUnusedComponent:     "ERR_UNREFERENCED_COMPONENT",
	RuleReferenceExists:     "ERR_COMPONENT_NOT_FOUND",
	RuleReferenceInside:     "ERR_REFERENCE_ESCAPE",
	RuleItemType:            "ERR_ITEM_TYPE_MISMATCH",
	RuleComponentCount:      "ERR_COMPONENT_COUNT",
	RuleMediaExists:         "ERR_MEDIA_NOT_FOUND",
	RuleMediaInside:         "ERR_PATH_ESCAPE",
	RuleScreenshotsDistinct: "ERR_DUPLICATE_MEDIA_PATH",
	RuleMediaSize:           "ERR_MEDIA_TOO_LARGE",
	RuleProjectLocation:     "ERR_PROJECT_LOCATION",
	RuleImageComponent:      "ERR_INVALID_IMAGE_COMPONENT",
}

// CodeUnparsedFile is the code of [RuleItemFiles], which also names a problem of
// the parser phase.
const CodeUnparsedFile = document.CodeInvalidYAML

// Rules lists the rules this package decides, in alphabetical order.
func Rules() []Rule {
	return slices.Sorted(maps.Keys(codes))
}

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
	item     *item
	found    []Diagnostic
	deferred []Deferred
}

func (c *check) report(rule Rule, pointer, message string, related ...Location) {
	c.found = append(c.found, Diagnostic{
		Diagnostic: c.source.Diagnose(PhaseSemantic, codes[rule], pointer, message),
		Related:    related,
	})
}

func (c *check) lack(rule Rule, pointer, missing string) {
	c.deferred = append(c.deferred, Deferred{Rule: rule, Pointer: pointer, Missing: missing})
}

// spec is a field of the document's spec, or nil.
func (c *check) spec(name string) any {
	return lookup(c.source.Value(), "spec", name)
}

func (c *check) run(family document.Family) {
	// A component document is not an item document, and none of these rules is
	// about one.
	if family == document.Component {
		return
	}

	if c.item == nil {
		c.lack(RuleItemName, "/metadata/slug", missingRoot)
	} else {
		c.itemName()
		c.itemFiles()
	}

	switch family {
	case document.Blueprint:
		c.references()
	case document.Listing:
		c.itemType()
		c.media()
	case document.Agent:
		c.media()
	case document.Project:
		c.location()
		c.images()
	case document.Component:
	}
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

	c.report(RuleItemName, "/metadata/slug", message)
}

func (c *check) itemFiles() {
	for _, file := range c.item.files {
		if file.source == nil {
			c.report(RuleItemFiles, "", "a file of the item does not parse: "+file.path, Location{Artifact: file.path})
		}
	}
}

// references decides the rules between a blueprint and the component documents
// beside it (blueprint v2 §3 and §4.1).
func (c *check) references() {
	nodes, _ := c.spec("nodes").(map[string]any) //nolint:errcheck // the schema requires an object
	used := map[string]bool{}

	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		pointer := document.Pointer("spec", "nodes", name, "componentRef")
		reference, _ := lookup(nodes[name], "componentRef").(string) //nolint:errcheck // the schema requires a string

		if !isLocal(reference) {
			c.lack(rulePinnedContract, pointer,
				fmt.Sprintf("contract:%s@%v", reference, lookup(nodes[name], "revision")))

			continue
		}

		if c.item == nil {
			c.lack(rulePinnedContract, pointer, missingRoot)

			continue
		}

		if file := c.reference(pointer, reference); file != "" {
			used[file] = true
		}
	}

	if c.item == nil {
		return
	}

	for _, component := range c.item.components() {
		if !used[component.resolved] {
			c.report(RuleUnusedComponent, "/spec/nodes",
				"no node uses the component document "+component.path, Location{Artifact: component.path})
		}
	}
}

// isLocal says whether a componentRef names a file of the item (blueprint v2
// §4.1), and not a component of a catalog.
func isLocal(reference string) bool {
	return strings.HasPrefix(reference, "./") || strings.HasPrefix(reference, "../")
}

// reference finds the component document a node names in its item, or reports
// why there is none.
func (c *check) reference(pointer, reference string) string {
	target := c.item.resolve(reference)

	if !contains(c.item.resolved, target) {
		c.report(RuleReferenceInside, pointer, "leads outside the item")

		return ""
	}

	if !isRegular(target) {
		c.report(RuleReferenceExists, pointer, "there is no component document at this path")

		return ""
	}

	for _, component := range c.item.components() {
		if component.resolved == target && awaitsBuild(component) {
			c.lack(ruleFinishedComponent, pointer, "source:"+reference)

			break
		}
	}

	return target
}

// awaitsBuild says whether a component has a recipe for its image and no image.
func awaitsBuild(component *itemFile) bool {
	workload := lookup(component.source.Value(), "spec", "workload")

	return lookup(workload, "build") != nil && lookup(workload, "source") == nil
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
		c.report(RuleItemType, pointer, "must be BLUEPRINT: the item holds a blueprint.yaml")
	case !component && !holdsBlueprint:
		c.report(RuleItemType, pointer, "must be COMPONENT: the item holds no blueprint.yaml")
	}

	if count := len(c.item.components()); component && count != 1 {
		c.report(RuleComponentCount, pointer,
			fmt.Sprintf("a COMPONENT item holds exactly one component document, and this one holds %d", count))
	}
}

func (c *check) location() {
	if c.item == nil {
		c.lack(RuleProjectLocation, "", missingRoot)

		return
	}

	if c.item.directory != Directory {
		c.report(RuleProjectLocation, "", "a project's config must be in a directory named "+Directory)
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
			c.report(RuleImageComponent, pointer, "no component document of the project has this file name")
		case 1:
		default:
			c.report(RuleImageComponent, pointer,
				fmt.Sprintf("%d component documents of the project share this file name", count))
		}
	}
}
