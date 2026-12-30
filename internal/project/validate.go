package project

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Status is the outcome for a document, within what this package checks.
type Status string

// The statuses of core v2 §6.1.
const (
	StatusValid   Status = "VALID"
	StatusInvalid Status = "INVALID"
	// StatusIncomplete says that nothing is wrong, and that a rule was deferred.
	StatusIncomplete Status = "INCOMPLETE"
)

// scope is the largest scope of core v2 §6.1 that is checked in full.
const scope = "document"

// Result is what was found out about one document. A file is named with forward
// slashes on every system, in every part of a report.
type Result struct {
	File string `json:"file"`
	// Kind is the document's kind, or "" when the file does not say.
	Kind        string       `json:"kind"`
	Status      Status       `json:"status"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Deferred    []Deferred   `json:"deferred"`
}

// Skipped is a YAML file of an item that was not checked as a document, or a
// directory that a search did not look in.
type Skipped struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// Report is the outcome of a validation. A status covers the specifications'
// document scope, and says nothing about what the platform checks after it.
type Report struct {
	Status    Status   `json:"status"`
	Scope     string   `json:"validationScope"`
	Rules     []Rule   `json:"rules"`
	Documents []Result `json:"documents"`
	// Incomplete are the .musher/ directories with no config that a search found.
	// They make the report INVALID, and their documents are not checked.
	Incomplete []string  `json:"incomplete"`
	Skipped    []Skipped `json:"skipped"`
}

// PathError reports a path that names nothing to validate.
type PathError struct {
	Path   string
	Reason string
}

// Error implements the error interface.
func (e *PathError) Error() string {
	return e.Path + " " + e.Reason
}

// itemDocuments is the file name each family fixes for its item document. A
// component has none: it sits inside an item.
var itemDocuments = map[document.Family]string{
	document.Blueprint: BlueprintFile,
	document.Listing:   ListingFile,
	document.Agent:     AgentFile,
	document.Project:   ConfigFile,
}

var kinds = map[string]document.Family{
	"COMPONENT": document.Component,
	"BLUEPRINT": document.Blueprint,
	"LISTING":   document.Listing,
	"AGENT":     document.Agent,
	"PROJECT":   document.Project,
}

// unsupportedKind is a kind of the specifications this package has no schema
// for.
const unsupportedKind = "DESK"

// deskFile is the name of a desk's document.
const deskFile = "desk.yaml"

// Validate checks the documents each path names: every document of a project or
// an item for a directory, or of all those below it when it is neither, and one
// document for a file. The error is a [PathError] or an [IncompleteError] when a
// path is not usable.
func Validate(paths ...string) (*Report, error) {
	report := newReport()

	for _, name := range paths {
		if err := report.add(name); err != nil {
			return nil, err
		}
	}

	report.conclude()

	return report, nil
}

func newReport() *Report {
	return &Report{
		Status: StatusValid, Scope: scope, Rules: Rules(),
		Documents: []Result{}, Incomplete: []string{}, Skipped: []Skipped{},
	}
}

// conclude settles the report's status from its documents'.
func (r *Report) conclude() {
	if len(r.Incomplete) > 0 {
		r.Status = StatusInvalid

		return
	}

	for i := range r.Documents {
		switch r.Documents[i].Status {
		case StatusInvalid:
			r.Status = StatusInvalid

			return
		case StatusIncomplete:
			r.Status = StatusIncomplete
		case StatusValid:
		}
	}
}

func (r *Report) add(name string) error {
	info, err := os.Stat(name)
	if err != nil {
		return &PathError{Path: name, Reason: "does not exist or cannot be read"}
	}

	if !info.IsDir() {
		_, err = r.addFile(name)

		return err
	}

	root, err := itemRoot(name)
	if err != nil {
		return err
	}

	if root == "" {
		return r.addTree(name)
	}

	opened, err := openItem(root)
	if err != nil {
		return err
	}

	return r.addItem(opened)
}

// addTree checks everything below a directory that is neither a project nor an
// item.
func (r *Report) addTree(directory string) error {
	found, err := r.search(directory)
	if err != nil {
		return err
	}

	if !found {
		if desk := filepath.Join(directory, deskFile); isDesk(desk) {
			_, err := r.addFile(desk)

			return err
		}

		return &PathError{
			Path:   directory,
			Reason: "holds no " + Directory + " directory, blueprint.yaml, listing.yaml or agent.yaml, and neither does any directory below it",
		}
	}

	return nil
}

// isDesk says whether a file is a desk, which a folder is told of in the words of the file.
func isDesk(name string) bool {
	if !exists(name) {
		return false
	}

	source, _ := parseFile(name, name)

	return source != nil && lookup(source.Value(), "kind") == unsupportedKind
}

func (r *Report) addItem(opened *item) error {
	for _, file := range opened.files {
		if err := r.addDocument(opened, file); err != nil {
			return err
		}
	}

	return nil
}

// itemRoot is the item a directory means: its project if it has one, itself if
// it holds an item document, or "" when it is neither.
func itemRoot(directory string) (string, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return "", clierrors.Errorf("find the absolute path of %s: %w", directory, err)
	}

	if filepath.Base(absolute) == Directory {
		return directory, requireConfig(directory)
	}

	if project := filepath.Join(directory, Directory); isDirectory(project) {
		return project, requireConfig(project)
	}

	if holdsItem(directory) {
		return directory, nil
	}

	return "", nil
}

// holdsItem says whether a directory outside a project is an item: it holds an
// item document.
func holdsItem(directory string) bool {
	for _, family := range []document.Family{document.Blueprint, document.Listing, document.Agent} {
		if exists(filepath.Join(directory, itemDocuments[family])) {
			return true
		}
	}

	return false
}

// addFile checks one file, against its item when it is an item document. It
// answers what it read, which is nil when the file does not parse.
func (r *Report) addFile(name string) (*document.Document, error) {
	// A file named by hand is read wherever it leads: only a link that a
	// document of an item brings in is refused.
	source, refused := parseFile(name, name)
	alone := &itemFile{path: filepath.Base(name), source: source, refused: refused}

	absolute, err := filepath.Abs(name)
	if err != nil {
		return nil, clierrors.Errorf("find the absolute path of %s: %w", name, err)
	}

	around := &item{root: filepath.Dir(name), directory: filepath.Base(filepath.Dir(absolute))}

	before := len(r.Skipped)

	if err := r.addDocument(around, alone); err != nil {
		return nil, err
	}

	if len(r.Skipped) > before {
		return nil, &PathError{Path: name, Reason: "is not a document that can be checked: " + r.Skipped[before].Reason}
	}

	return source, nil
}

// addDocument checks a file of an item, or records why it is not a document.
func (r *Report) addDocument(around *item, file *itemFile) error {
	name := filepath.Join(around.root, filepath.FromSlash(file.path))

	if file.source == nil {
		r.record(name, "", file.refused, nil)

		return nil
	}

	kind, _ := lookup(file.source.Value(), "kind").(string) //nolint:errcheck // "" when it is not one

	family, known := familyOf(around, file, kind)
	if !known {
		r.unknown(name, kind, file.source)

		return nil
	}

	// The kind is a document's value, so it is repeated only when it is a known one.
	if _, named := kinds[kind]; !named {
		kind = ""
	}

	refused, err := file.source.ValidateStructure(family)
	if err != nil {
		return clierrors.Errorf("check %s: %w", name, err)
	}

	if len(refused) > 0 {
		r.record(name, kind, refused, nil)

		return nil
	}

	registry, err := protocols()
	if err != nil {
		return err
	}

	decided := &check{source: file.source, protocols: registry}

	if path.Base(file.path) == itemDocuments[family] {
		decided.item, err = itemOf(around, file)
		if err != nil {
			return err
		}
	}

	if err := decided.run(family); err != nil {
		return err
	}

	r.finish(&Result{File: name, Kind: kind, Diagnostics: decided.found, Deferred: decided.deferred})

	return nil
}

// itemOf is the item an item document belongs to: the directory holding it.
func itemOf(around *item, file *itemFile) (*item, error) {
	directory := path.Dir(file.path)
	if directory == "." && around.resolved != "" {
		return around, nil
	}

	return openItem(filepath.Join(around.root, filepath.FromSlash(directory)))
}

// familyOf decides what a file is checked as. The name decides at an item's
// root, so that a missing or misspelled kind is reported there.
func familyOf(around *item, file *itemFile, kind string) (document.Family, bool) {
	for family, name := range itemDocuments {
		if file.path == name && (family != document.Project || around.directory == Directory) {
			return family, true
		}
	}

	family, known := kinds[kind]

	return family, known
}

// unknown records a file whose kind is not one this package checks. A
// specVersion is what marks it as a Musher document all the same.
func (r *Report) unknown(name, kind string, source *document.Document) {
	switch {
	case kind == unsupportedKind:
		r.Skipped = append(r.Skipped, Skipped{File: filepath.ToSlash(name), Reason: "a desk is not supported yet"})
	case lookup(source.Value(), "specVersion") == nil:
		r.Skipped = append(r.Skipped, Skipped{File: filepath.ToSlash(name), Reason: "it states no specVersion and no kind of Musher document"})
	case lookup(source.Value(), "kind") == nil:
		r.record(name, "", []document.Diagnostic{source.Diagnose(
			document.PhaseStructural, document.CodeMissingField, "", `missing field "kind"`)}, nil)
	default:
		r.record(name, "", []document.Diagnostic{source.Diagnose(
			document.PhaseStructural, document.CodeWrongKind, "/kind",
			fmt.Sprintf("must be one of %v", slices.Sorted(maps.Keys(kinds))))}, nil)
	}
}

func (r *Report) record(name, kind string, found []document.Diagnostic, deferred []Deferred) {
	result := &Result{File: name, Kind: kind, Deferred: deferred}
	for i := range found {
		result.Diagnostics = append(result.Diagnostics, Diagnostic{Diagnostic: found[i]})
	}

	r.finish(result)
}

func (r *Report) finish(result *Result) {
	result.File = filepath.ToSlash(result.File)
	for i := range result.Diagnostics {
		result.Diagnostics[i].File = filepath.ToSlash(result.Diagnostics[i].File)
	}

	result.Status = StatusValid

	if len(result.Deferred) > 0 {
		result.Status = StatusIncomplete
	}

	if anyError(result.Diagnostics) {
		result.Status = StatusInvalid
	}

	// Lists are never null in JSON.
	if result.Diagnostics == nil {
		result.Diagnostics = []Diagnostic{}
	}

	if result.Deferred == nil {
		result.Deferred = []Deferred{}
	}

	r.Documents = append(r.Documents, *result)
}

func isError(found *Diagnostic) bool {
	return found.Severity == document.SeverityError
}

func anyError(found []Diagnostic) bool {
	for i := range found {
		if isError(&found[i]) {
			return true
		}
	}

	return false
}
