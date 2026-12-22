package project

import (
	"maps"
	"slices"

	"github.com/musher-dev/musher-cli/internal/document"
)

// Rule is a requirement of the specifications, by its ID.
type Rule string

// The rules this package decides: every one that the specifications give the
// semantic phase and that the document scope of core v2 §6.1 covers.
const (
	// Core v2: items (§4.1) and placeholders (§5.2).
	RuleItemName             Rule = "CORE-ITEM-001"
	RuleItemFiles            Rule = "CORE-ITEM-002"
	RulePlaceholderGrammar   Rule = "CORE-PLACEHOLDER-001"
	RulePlaceholderReserved  Rule = "CORE-PLACEHOLDER-002"
	RulePlaceholderPermitted Rule = "CORE-PLACEHOLDER-003"

	// Component v2.
	RuleWorkerEndpoint     Rule = "COMP-TYPE-003"
	RuleExternalEndpoint   Rule = "COMP-EXT-004"
	RuleBuildSecret        Rule = "COMP-BUILD-004" //nolint:gosec // an ID, not a credential
	RuleEndpointExists     Rule = "COMP-EP-001"
	RuleProbeHTTP          Rule = "COMP-EP-002"
	RuleReadiness          Rule = "COMP-EP-003"
	RulePublicProperty     Rule = "COMP-EP-004"
	RuleTrustBundle        Rule = "COMP-EP-006"
	RuleProbeCredential    Rule = "COMP-EP-010" //nolint:gosec // an ID, not a credential
	RuleViewerProperty     Rule = "COMP-EP-012"
	RuleOIDCProperty       Rule = "COMP-EP-014"
	RuleServerName         Rule = "COMP-EP-020"
	RuleProbeTCP           Rule = "COMP-PROBE-001"
	RuleProbeGRPC          Rule = "COMP-PROBE-002"
	RuleProbeHeader        Rule = "COMP-PROBE-005"
	RuleEnvVarDistinct     Rule = "COMP-ENVVAR-002"
	RuleVolumeMount        Rule = "COMP-VOL-001"
	RuleDirectoryMount     Rule = "COMP-DIR-002"
	RuleFileInput          Rule = "COMP-FILE-002"
	RuleFileMount          Rule = "COMP-FILE-003"
	RuleSchedule           Rule = "COMP-JOB-002"
	RuleTimeLimit          Rule = "COMP-JOB-006"
	RuleRecommendedCompute Rule = "COMP-COMPUTE-002"
	RuleInputUsed          Rule = "COMP-INPUT-001"
	RuleForwardedInput     Rule = "COMP-OUT-002"
	RuleForwardedPresence  Rule = "COMP-OUT-003"
	RuleForwardedMember    Rule = "COMP-OUT-004"
	RuleTemplatePath       Rule = "COMP-PLACEHOLDER-001"
	RuleValueSchema        Rule = "COMP-VAL-003"
	RuleKnownValue         Rule = "COMP-VAL-005"
	RuleArrayValue         Rule = "COMP-VAL-006"
	RuleValuePattern       Rule = "COMP-VAL-007"
	RuleProvidedConnection Rule = "COMP-CONNECTION-005"

	// Blueprint v2.
	RuleUnusedComponent   Rule = "BP-ID-003"
	RuleDependency        Rule = "BP-REF-002"
	RuleFinishedComponent Rule = "BP-REF-003"
	RuleReferenceExists   Rule = "BP-REF-004"
	RuleReferenceInside   Rule = "BP-REF-005"
	RuleValueCycle        Rule = "BP-BIND-002"
	RuleOutputBinding     Rule = "BP-BIND-006"
	RuleBindingNames      Rule = "BP-BIND-007"
	RuleValueSecret       Rule = "BP-BIND-008" //nolint:gosec // an ID, not a credential
	RuleTemplateNames     Rule = "BP-BIND-009"
	RuleTemplateURL       Rule = "BP-BIND-010"
	RuleLiteralSecret     Rule = "BP-BIND-012" //nolint:gosec // an ID, not a credential
	RuleComputeRequired   Rule = "BP-NODE-001"
	RuleComputeForbidden  Rule = "BP-NODE-002"
	RuleVolumeAllocation  Rule = "BP-NODE-004"
	RuleExposure          Rule = "BP-NODE-005"
	RuleAccess            Rule = "BP-NODE-007"
	RuleSelection         Rule = "BP-NODE-008"
	RuleAPIKey            Rule = "BP-ACCESS-016" //nolint:gosec // an ID, not a credential
	RuleStartOrder        Rule = "BP-ORDER-002"
	RuleStartCycle        Rule = "BP-ORDER-003"
	RuleHostMount         Rule = "BP-HOST-003"
	RuleParameterUsed     Rule = "BP-PARAM-001"
	RuleSharedSchema      Rule = "BP-PARAM-002"
	RuleRequiredInput     Rule = "BP-PARAM-003"
	RuleGeneratedType     Rule = "BP-PARAM-004"
	RuleValueTypes        Rule = "BP-PARAM-008"
	RuleDeploymentFact    Rule = "BP-PARAM-011"
	RuleHash              Rule = "BP-PARAM-012"
	RuleDefaultSecret     Rule = "BP-PARAM-014" //nolint:gosec // an ID, not a credential
	RuleGeneratorFits     Rule = "BP-PARAM-017"
	RuleOrigin            Rule = "BP-PLACEHOLDER-001"
	RuleConnectionBinding Rule = "BP-CONNECTION-001"
	RuleProvidedBinding   Rule = "BP-CONNECTION-004"
	RuleEnumLabel         Rule = "BP-UI-003"
	RuleParameterOffered  Rule = "BP-UI-005"
	RuleOptionDistinct    Rule = "BP-UI-006"
	RuleOptionFits        Rule = "BP-UI-007"
	RuleExport            Rule = "BP-EXPORT-002"
	RuleExportPath        Rule = "BP-EXPORT-003"
	RuleImportBinding     Rule = "BP-EXPORT-004"

	// Listing v2, whose rules about Markdown and images also hold for an agent.
	RuleItemType            Rule = "LIST-ITEM-001"
	RuleComponentCount      Rule = "LIST-ITEM-002"
	RuleNoRawHTML           Rule = "LIST-MD-001"
	RuleLinkScheme          Rule = "LIST-MD-002"
	RuleImageLocal          Rule = "LIST-MD-003"
	RuleMediaExists         Rule = "LIST-MEDIA-001"
	RuleMediaInside         Rule = "LIST-MEDIA-002"
	RuleScreenshotsDistinct Rule = "LIST-MEDIA-003"
	RuleMediaSize           Rule = "LIST-MEDIA-004"

	// Agent v2.
	RuleAgentAccount   Rule = "AGENT-ACCOUNT-001"
	RuleAgentAccess    Rule = "AGENT-ACCESS-001"
	RuleAgentChannel   Rule = "AGENT-PLACE-001"
	RuleAgentFrontDoor Rule = "AGENT-PLACE-002"

	// Project v2.
	RuleProjectLocation Rule = "PROJ-LOC-001"
	RuleImageComponent  Rule = "PROJ-IMG-002"
)

// The codes that more than one place reports.
const (
	codeMalformedPlaceholder  document.Code = "ERR_MALFORMED_PLACEHOLDER"
	codeUnknownNamespace      document.Code = "ERR_UNKNOWN_PLACEHOLDER_NAMESPACE"
	codeNamespaceNotPermitted document.Code = "ERR_NAMESPACE_NOT_PERMITTED"
	codeUnknownEndpoint       document.Code = "ERR_UNKNOWN_ENDPOINT"
	codeEndpointNotExposable  document.Code = "ERR_ENDPOINT_NOT_EXPOSABLE"
	codeEndpointNotHTTP       document.Code = "ERR_ENDPOINT_NOT_HTTP"
	codeEndpointNotOIDC       document.Code = "ERR_ENDPOINT_NOT_OIDC_CLIENT"
	codeUnknownInput          document.Code = "ERR_UNKNOWN_INPUT"
	codeInputNotGuaranteed    document.Code = "ERR_INPUT_NOT_GUARANTEED"
	codeValueConstraint       document.Code = "ERR_VALUE_CONSTRAINT"
	codeSensitiveLiteral      document.Code = "ERR_SENSITIVE_LITERAL"
	codeConflictingEnvVar     document.Code = "ERR_CONFLICTING_ENV_VAR"
	codeInvalidMount          document.Code = "ERR_INVALID_MOUNT"
	codeInvalidValueSchema    document.Code = "ERR_INVALID_VALUE_SCHEMA"
	codeInvalidProvided       document.Code = "ERR_INVALID_PROVIDED_CONNECTION"
	codeInvalidDependency     document.Code = "ERR_INVALID_DEPENDENCY"
	codeUnknownNode           document.Code = "ERR_UNKNOWN_NODE"
	codeUnknownOutput         document.Code = "ERR_UNKNOWN_OUTPUT"
	codeUnknownParameter      document.Code = "ERR_UNKNOWN_PARAMETER"
	codeIncompatibleType      document.Code = "ERR_INCOMPATIBLE_TYPE"
	codeInvalidAllocation     document.Code = "ERR_INVALID_VOLUME_ALLOCATION"
	codeInvalidStartOrder     document.Code = "ERR_INVALID_START_ORDER"
	codeInvalidHostMount      document.Code = "ERR_INVALID_HOST_MOUNT"
	codeInvalidHashed         document.Code = "ERR_INVALID_HASHED_PARAMETER"
	codeInvalidConnection     document.Code = "ERR_INVALID_CONNECTION_BINDING"
	codeNotExportable         document.Code = "ERR_ENDPOINT_NOT_EXPORTABLE"
	codeInvalidImport         document.Code = "ERR_INVALID_IMPORT_BINDING"
)

// codes are those each rule reports.
var codes = map[Rule][]document.Code{
	RuleItemName:             {"ERR_SLUG_MISMATCH"},
	RuleItemFiles:            {document.CodeInvalidYAML},
	RulePlaceholderGrammar:   {codeMalformedPlaceholder},
	RulePlaceholderReserved:  {codeUnknownNamespace},
	RulePlaceholderPermitted: {codeNamespaceNotPermitted},
	RuleWorkerEndpoint:       {codeEndpointNotExposable},
	RuleExternalEndpoint:     {codeUnknownEndpoint},
	RuleBuildSecret:          {codeUnknownInput, codeValueConstraint, codeInputNotGuaranteed, codeConflictingEnvVar},
	RuleEndpointExists:       {codeUnknownEndpoint},
	RuleProbeHTTP:            {codeUnknownEndpoint, codeEndpointNotHTTP},
	RuleReadiness:            {"ERR_READINESS_REQUIRED"},
	RulePublicProperty:       {"ERR_ENDPOINT_NOT_URL_ADDRESSED", "ERR_ENDPOINT_NOT_PORT_ADDRESSED"},
	RuleTrustBundle:          {codeUnknownInput, codeValueConstraint, codeInputNotGuaranteed},
	RuleProbeCredential:      {codeUnknownInput, codeValueConstraint, codeInputNotGuaranteed, codeSensitiveLiteral},
	RuleViewerProperty:       {codeEndpointNotHTTP, codeEndpointNotExposable, codeValueConstraint},
	RuleOIDCProperty:         {codeEndpointNotOIDC},
	RuleServerName:           {"WARN_ENDPOINT_SERVER_NAME"},
	RuleProbeTCP:             {codeUnknownEndpoint, "ERR_ENDPOINT_NOT_TCP"},
	RuleProbeGRPC:            {codeUnknownEndpoint, "ERR_ENDPOINT_NOT_GRPC"},
	RuleProbeHeader:          {codeUnknownInput, codeValueConstraint, codeInputNotGuaranteed},
	RuleEnvVarDistinct:       {codeConflictingEnvVar},
	RuleVolumeMount:          {codeInvalidMount},
	RuleDirectoryMount:       {codeInvalidMount},
	RuleFileInput:            {codeUnknownInput, codeValueConstraint, codeInputNotGuaranteed},
	RuleFileMount:            {codeInvalidMount},
	RuleSchedule:             {"ERR_INVALID_SCHEDULE"},
	RuleTimeLimit:            {"ERR_TIME_LIMIT_NOT_UNDER_SCHEDULE"},
	RuleRecommendedCompute:   {"ERR_INVALID_COMPUTE"},
	RuleInputUsed:            {"ERR_UNUSED_INPUT"},
	RuleForwardedInput:       {codeUnknownInput, codeValueConstraint},
	RuleForwardedPresence:    {codeInputNotGuaranteed},
	RuleForwardedMember:      {codeUnknownInput, "ERR_UNKNOWN_CONNECTION_MEMBER", codeValueConstraint},
	RuleTemplatePath:         {codeUnknownEndpoint, "ERR_UNKNOWN_ENDPOINT_PROPERTY"},
	RuleValueSchema:          {codeInvalidValueSchema},
	RuleKnownValue:           {codeValueConstraint, codeSensitiveLiteral},
	RuleArrayValue:           {codeValueConstraint},
	RuleValuePattern:         {codeInvalidValueSchema},
	RuleProvidedConnection:   {codeInvalidProvided},
	RuleUnusedComponent:      {"ERR_UNREFERENCED_COMPONENT"},
	RuleDependency:           {codeInvalidDependency},
	RuleFinishedComponent:    {codeInvalidDependency},
	RuleReferenceExists:      {"ERR_COMPONENT_NOT_FOUND"},
	RuleReferenceInside:      {"ERR_REFERENCE_ESCAPE"},
	RuleValueCycle:           {"ERR_VALUE_CYCLE"},
	RuleOutputBinding:        {codeUnknownNode, codeUnknownOutput},
	RuleBindingNames:         {codeUnknownInput, codeUnknownParameter},
	RuleValueSecret:          {codeSensitiveLiteral},
	RuleTemplateNames:        {codeUnknownParameter, codeUnknownNode, codeUnknownOutput, codeIncompatibleType},
	RuleTemplateURL:          {"ERR_INVALID_TEMPLATE"},
	RuleLiteralSecret:        {codeSensitiveLiteral},
	RuleComputeRequired:      {"ERR_COMPUTE_REQUIRED"},
	RuleComputeForbidden:     {"ERR_COMPUTE_FORBIDDEN"},
	RuleVolumeAllocation:     {codeInvalidAllocation},
	RuleExposure:             {codeUnknownEndpoint, codeEndpointNotExposable, "ERR_ENDPOINT_NOT_PUBLIC"},
	RuleAccess:               {codeEndpointNotHTTP, "ERR_VIEWER_IDENTITY_NOT_FORWARDED"},
	RuleSelection:            {codeEndpointNotOIDC, "ERR_EXEMPTION_NOT_DECLARED"},
	RuleAPIKey:               {codeUnknownParameter, "ERR_INVALID_API_KEY_PARAMETER"},
	RuleStartOrder:           {codeUnknownNode, codeInvalidStartOrder},
	RuleStartCycle:           {"ERR_START_CYCLE"},
	RuleHostMount:            {codeUnknownNode, codeUnknownEndpoint, codeInvalidHostMount},
	RuleParameterUsed:        {"ERR_UNBOUND_PARAMETER"},
	RuleSharedSchema:         {"ERR_CONFLICTING_INPUT_SCHEMA"},
	RuleRequiredInput:        {"ERR_UNSATISFIED_REQUIRED_INPUT"},
	RuleGeneratedType:        {codeValueConstraint},
	RuleValueTypes:           {codeIncompatibleType, codeValueConstraint},
	RuleDeploymentFact:       {"ERR_UNKNOWN_DEPLOYMENT_FACT"},
	RuleHash:                 {codeUnknownParameter, codeInvalidHashed, codeValueConstraint},
	RuleDefaultSecret:        {codeSensitiveLiteral},
	RuleGeneratorFits:        {"WARN_GENERATOR_OUTSIDE_SCHEMA"},
	RuleOrigin:               {"ERR_INVALID_PARAMETER_ORIGIN"},
	RuleConnectionBinding:    {codeInvalidConnection},
	RuleProvidedBinding:      {codeUnknownNode, "ERR_UNKNOWN_PROVIDED_CONNECTION", codeInvalidConnection},
	RuleEnumLabel:            {"ERR_UNKNOWN_ENUM_MEMBER"},
	RuleParameterOffered:     {"ERR_PARAMETER_NOT_OFFERED"},
	RuleOptionDistinct:       {codeValueConstraint},
	RuleOptionFits:           {codeValueConstraint},
	RuleExport:               {codeUnknownNode, codeUnknownEndpoint, codeNotExportable},
	RuleExportPath:           {"ERR_INVALID_EXPORT_PATH"},
	RuleImportBinding:        {codeInvalidImport, codeIncompatibleType},
	RuleItemType:             {"ERR_ITEM_TYPE_MISMATCH"},
	RuleComponentCount:       {"ERR_COMPONENT_COUNT"},
	RuleNoRawHTML:            {"ERR_RAW_HTML"},
	RuleLinkScheme:           {"ERR_DISALLOWED_SCHEME"},
	RuleImageLocal:           {"ERR_IMAGE_NOT_LOCAL"},
	RuleMediaExists:          {"ERR_MEDIA_NOT_FOUND"},
	RuleMediaInside:          {"ERR_PATH_ESCAPE"},
	RuleScreenshotsDistinct:  {"ERR_DUPLICATE_MEDIA_PATH"},
	RuleMediaSize:            {"ERR_MEDIA_TOO_LARGE"},
	RuleAgentAccount:         {"ERR_UNKNOWN_ACCOUNT"},
	RuleAgentAccess:          {"ERR_UNKNOWN_CREDENTIAL"},
	RuleAgentChannel:         {"ERR_UNKNOWN_CHANNEL"},
	RuleAgentFrontDoor:       {"ERR_CHANNEL_NOT_INBOUND"},
	RuleProjectLocation:      {"ERR_PROJECT_LOCATION"},
	RuleImageComponent:       {"ERR_INVALID_IMAGE_COMPONENT"},
}

// Rules lists the rules this package decides, in alphabetical order.
func Rules() []Rule {
	return slices.Sorted(maps.Keys(codes))
}
