package project

import "github.com/musher-dev/musher-cli/internal/document"

// What a blueprint must select before a property of an endpoint exists.
const (
	needsPublic = "PUBLIC"
	needsViewer = "viewerIdentity"
)

// The viewer identity modes of blueprint v2 §4.5.
const (
	modeHeader    = "HEADER"
	modeAssertion = "ASSERTION"
	modeOIDC      = "OIDC"
)

const propertyProxyCIDRs = "trustedProxyCIDRs"

// The protocol sets of component v2 §5.2.
var (
	urlAddressed  = []string{"HTTP", "HTTPS", "WS", "GRPC"}
	portAddressed = []string{"TCP", "UDP"}
	httpRouted    = []string{"HTTP", "HTTPS", "WS"}
)

// endpointProperty is a row of component v2 §5.2's table of what an endpoint
// tells the workloads that read it.
type endpointProperty struct {
	// kind is the logical type of its value.
	kind string
	// protocols are those of the endpoints that have it, or nil for every one.
	// Another breaks rule, with the code mismatch.
	protocols []string
	rule      Rule
	mismatch  document.Code
	needs     string
	// mode and claim are what a blueprint must select for a viewer property.
	mode, claim string
}

var endpointProperties = map[string]endpointProperty{
	"publicURL":               publicProperty(typeString, urlAddressed, "ERR_ENDPOINT_NOT_URL_ADDRESSED"),
	"publicHostname":          publicProperty(typeString, urlAddressed, "ERR_ENDPOINT_NOT_URL_ADDRESSED"),
	"publicAddress":           publicProperty(typeString, portAddressed, "ERR_ENDPOINT_NOT_PORT_ADDRESSED"),
	"publicPort":              publicProperty("integer", portAddressed, "ERR_ENDPOINT_NOT_PORT_ADDRESSED"),
	"privateHostname":         {kind: typeString},
	"privatePort":             {kind: "integer"},
	"privateAddress":          {kind: typeString},
	"viewerIdentityHeader":    viewerProperty(typeString, modeHeader, ""),
	propertyProxyCIDRs:        viewerProperty("array", modeHeader, ""),
	"viewerEmailHeader":       viewerProperty(typeString, modeHeader, "EMAIL"),
	"viewerNameHeader":        viewerProperty(typeString, modeHeader, "NAME"),
	"viewerAssertionHeader":   viewerProperty(typeString, modeAssertion, ""),
	"viewerAssertionIssuer":   viewerProperty(typeString, modeAssertion, ""),
	"viewerAssertionAudience": viewerProperty(typeString, modeAssertion, ""),
	"viewerAssertionKeysURL":  viewerProperty(typeString, modeAssertion, ""),
	"oidcIssuerURL":           viewerProperty(typeString, modeOIDC, ""),
	"oidcClientID":            viewerProperty(typeString, modeOIDC, ""),
	"oidcClientSecret":        viewerProperty(typeString, modeOIDC, ""),
}

func publicProperty(kind string, protocols []string, mismatch document.Code) endpointProperty {
	return endpointProperty{kind: kind, protocols: protocols, rule: RulePublicProperty, mismatch: mismatch, needs: needsPublic}
}

func viewerProperty(kind, mode, claim string) endpointProperty {
	return endpointProperty{
		kind: kind, protocols: httpRouted, rule: RuleViewerProperty, mismatch: codeEndpointNotHTTP,
		needs: needsViewer, mode: mode, claim: claim,
	}
}
