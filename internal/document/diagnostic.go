package document

import (
	"strings"
)

// Phase is a validation phase of the specification (core v2 §6). Phases run in
// order, and a later one reports nothing until the earlier ones pass.
type Phase string

// The phases this package runs.
const (
	PhaseParser     Phase = "parser"
	PhaseStructural Phase = "structural"
)

// Severity says whether a diagnostic makes its document invalid.
type Severity string

// The severities of core v2 §7. A warning never changes a document's validity.
const (
	SeverityError   Severity = "ERROR"
	SeverityWarning Severity = "WARNING"
)

// Code is a diagnostic code of the specification. The code is what scripts
// match on; the message is free to change.
type Code string

// The codes of the parser phase (core v2 §6.2).
const (
	CodeInvalidUTF8       Code = "ERR_INVALID_UTF8"
	CodeInvalidYAML       Code = "ERR_INVALID_YAML"
	CodeMultipleDocuments Code = "ERR_MULTIPLE_DOCUMENTS"
	CodeNonStringKey      Code = "ERR_NON_STRING_KEY"
	CodeDuplicateKey      Code = "ERR_DUPLICATE_KEY"
	CodeAnchorOrAlias     Code = "ERR_ANCHOR_OR_ALIAS"
	CodeMergeKey          Code = "ERR_MERGE_KEY"
	CodeExplicitTag       Code = "ERR_EXPLICIT_TAG"
	CodeInvalidNumber     Code = "ERR_INVALID_NUMBER"
	CodeDocumentTooLarge  Code = "ERR_DOCUMENT_TOO_LARGE"
	CodeDepthExceeded     Code = "ERR_DEPTH_EXCEEDED"
	CodeScalarTooLong     Code = "ERR_SCALAR_TOO_LONG"
)

// The codes of the structural phase (core v2 §7).
const (
	CodeMissingField           Code = "ERR_MISSING_FIELD"
	CodeUnknownField           Code = "ERR_UNKNOWN_FIELD"
	CodeInvalidType            Code = "ERR_INVALID_TYPE"
	CodeInvalidValue           Code = "ERR_INVALID_VALUE"
	CodeWrongKind              Code = "ERR_WRONG_KIND"
	CodeUnsupportedSpecVersion Code = "ERR_UNSUPPORTED_SPEC_VERSION"
)

// severity follows from the code: core v2 §7 reports every WARN_ code at
// WARNING and every ERR_ code at ERROR.
func (c Code) severity() Severity {
	if strings.HasPrefix(string(c), "WARN_") {
		return SeverityWarning
	}

	return SeverityError
}

// Position is a place in a document's text. Both numbers count from 1, and a
// column counts characters. The zero Position means the place is not known.
type Position struct {
	Line   int
	Column int
}

// Diagnostic is one condition found in a document. Its JSON names are those of
// the specification's validation result, with the file and position added.
type Diagnostic struct {
	Code     Code     `json:"code"`
	Severity Severity `json:"severity"`
	Phase    Phase    `json:"phase"`
	// Pointer is the JSON Pointer the condition anchors to. For an unknown or
	// missing field that is the object, and the message names the field. A
	// parser diagnostic always points at the root, "": the document has no
	// values to point into yet.
	Pointer string `json:"path"`
	// Message never quotes a value from the document, which may be a secret.
	Message string `json:"message"`
	File    string `json:"file,omitempty"`
	// Line and Column are 0 when the place is not known.
	Line   int `json:"line,omitempty"`
	Column int `json:"column,omitempty"`
}
