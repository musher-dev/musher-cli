package client

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// schema is the part of an OpenAPI schema that a Go type can be held to.
type schema struct {
	Ref        string             `json:"$ref"`
	Type       string             `json:"type"`
	Properties map[string]*schema `json:"properties"`
	Required   []string           `json:"required"`
	Items      *schema            `json:"items"`
	AnyOf      []*schema          `json:"anyOf"`
	OneOf      []*schema          `json:"oneOf"`
	AllOf      []*schema          `json:"allOf"`
	Enum       []string           `json:"enum"`
}

type contractBody struct {
	Content map[string]struct {
		Schema *schema `json:"schema"`
	} `json:"content"`
}

// publicContract is testdata/public-contract.json: the part of a released
// platform-api's OpenAPI file that this package uses. scripts/public_contract.py
// writes it.
type publicContract struct {
	SHA256 string `json:"sha256"`
	Paths  map[string]map[string]struct {
		Parameters []struct {
			Name   string  `json:"name"`
			Schema *schema `json:"schema"`
		} `json:"parameters"`
		RequestBody *contractBody           `json:"requestBody"`
		Responses   map[string]contractBody `json:"responses"`
	} `json:"paths"`
	Components struct {
		Schemas map[string]*schema `json:"schemas"`
	} `json:"components"`
}

func loadContract(t *testing.T) *publicContract {
	t.Helper()

	return loadContractFile(t, "public-contract.json")
}

func loadContractFile(t *testing.T, name string) *publicContract {
	t.Helper()

	contract := &publicContract{}
	readJSON(t, filepath.Join("testdata", name), contract)

	return contract
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

const jsonBody = "application/json"

// TestTypesMatchThePublicContract holds every type this package reads or sends to
// the schemas of a released platform-api: that each field exists, is of the JSON
// type the Go type decodes, and is null or absent only where that is allowed.
//
// The types are written by hand. Generated ones carry every field of the
// platform, each optional one a pointer, and leave the unions as raw JSON. This
// check gives what generation would: Go decodes a field that is gone, or null, to
// its zero value without a word, and hand-written fixtures go on repeating it.
func TestTypesMatchThePublicContract(t *testing.T) {
	t.Parallel()

	contract := loadContract(t)

	type operation struct{ request, response any }

	operations := map[string]operation{
		"GET /v1/organizations":                                 {response: Page[Organization]{}},
		"GET /v1/organizations/{}/members":                      {response: Page[Member]{}},
		"GET /v1/organizations/{}/roles/{}":                     {response: Role{}},
		"GET /v1/organizations/{}/deployments":                  {response: Page[Deployment]{}},
		"GET /v1/organizations/{}/deployments:byName":           {response: Deployment{}},
		"POST /v1/organizations/{}/deployments:deployBlueprint": {DeployBlueprintInput{}, Deployment{}},
		"GET /v1/organizations/{}/deployments/{}/endpoints": {response: struct {
			Data []Endpoint `json:"data"`
		}{}},
		"GET /v1/organizations/{}/environments":                  {response: Page[Environment]{}},
		"GET /v1/organizations/{}/registry-credentials":          {response: Page[RegistryCredential]{}},
		"GET /v1/organizations/{}/agents":                        {response: Page[Agent]{}},
		"PUT /v1/organizations/{}/agents/mine/health-report":     {healthreport.AgentHealthReport{}, healthreport.AgentHealthReceipt{}},
		"PUT /v1/organizations/{}/agents/mine/access-report":     {AgentAccessReport{}, AgentAccessReceipt{}},
		"PUT /v1/organizations/{}/agents/mine/spec":              {sendAgentSpecInput{}, AgentSpecSent{}},
		"GET /v1/organizations/{}/agents/{}/spec":                {response: AgentSpec{}},
		"POST /v1/organizations/{}/agents":                       {AddAgentInput{}, Agent{}},
		"POST /v1/organizations/{}/agents/{}/spec:import":        {sendAgentSpecInput{}, AgentSpecSent{}},
		"GET /v1/organizations/{}/agents/{}/setup":               {response: AgentSetup{}},
		"GET /v1/organizations/{}/features":                      {response: OrganizationFeatures{}},
		"GET /v1/organizations/{}/desks":                         {response: Page[DeskSummary]{}},
		"GET /v1/organizations/{}/desks/{}":                      {response: Desk{}},
		"POST /v1/organizations/{}/desks/{}/staffings":           {staffDeskInput{}, Staffing{}},
		"POST /v1/organizations/{}/desks/{}/staffings/{}:end":    {response: Staffing{}},
		"GET /v1/organizations/{}/desk-staffings/mine":           {response: Page[Staffing]{}},
		"GET /v1/organizations/{}/desks/{}/document":             {response: HeldDesk{}},
		"GET /v1/organizations/{}/desks/{}/worklist":             {response: Page[WorkItem]{}},
		"POST /v1/organizations/{}/desks/{}/worklist":            {AddWorkItemInput{}, WorkItem{}},
		"GET /v1/organizations/{}/desks/{}/worklist/{}":          {response: WorkItem{}},
		"PATCH /v1/organizations/{}/desks/{}/worklist/{}":        {workLinksInput{}, WorkItem{}},
		"POST /v1/organizations/{}/desks/{}/worklist/{}:take":    {takeWorkItemInput{}, WorkItem{}},
		"POST /v1/organizations/{}/desks/{}/worklist/{}:close":   {CloseWorkItemInput{}, WorkItem{}},
		"POST /v1/organizations/{}/desks/{}/worklist:claim":      {ClaimWorklistInput{}, WorklistClaim{}},
		"POST /v1/organizations/{}/desks/{}/worklist:sync":       {SyncWorklistInput{}, WorklistSync{}},
		"GET /v1/deployments/{}":                                 {response: Deployment{}},
		"POST /v1/deployments/{}:update":                         {DeploymentUpdateInput{}, Deployment{}},
		"DELETE /v1/deployments/{}":                              {requiredReasonInput{}, Deployment{}},
		"POST /v1/deployments/{}:restart":                        {nodesActionInput{}, Deployment{}},
		"POST /v1/deployments/{}:redeploy":                       {nodesActionInput{}, Deployment{}},
		"POST /v1/deployments/{}:retry":                          {deploymentActionInput{}, Deployment{}},
		"POST /v1/deployments/{}:cancel":                         {requiredReasonInput{}, Deployment{}},
		"POST /v1/deployments/{}:suspend":                        {requiredReasonInput{}, Deployment{}},
		"POST /v1/deployments/{}:resume":                         {response: Deployment{}},
		"POST /v1/deployments/{}:editParameters":                 {EditParametersInput{}, editedParameters{}},
		"POST /v1/deployments/{}:rotateCredential":               {rotateCredentialInput{}, Deployment{}},
		"POST /v1/deployments/{}:setIdleStop":                    {IdleStopInput{}, IdleStop{}},
		"GET /v1/deployments/{}/idle-stop":                       {response: IdleStop{}},
		"GET /v1/deployments/{}/releases":                        {response: Page[Release]{}},
		"GET /v1/deployments/{}/metrics":                         {response: Metrics{}},
		"GET /v1/deployments/{}/credentials":                     {response: generatedCredentials{}},
		"POST /v1/deployments/{}/credentials/{}:reveal":          {response: RevealedCredential{}},
		"GET /v1/replicas":                                       {response: Page[ReplicaRecord]{}},
		"GET /v1/replicas/{}":                                    {response: ReplicaRecord{}},
		"POST /v1/replicas/{}:restart":                           {deploymentActionInput{}, ReplicaRecord{}},
		"POST /v1/deployments/{}:rollback":                       {deploymentRollbackInput{}, Deployment{}},
		"GET /v1/deployments/{}/replicas":                        {response: Rollout{}},
		"GET /v1/deployments/{}/activity":                        {response: Page[Activity]{}},
		"GET /v1/deployments/{}/log-entries":                     {response: Page[LogEntry]{}},
		"GET /v1/catalog/listings:bySlug":                        {response: Listing{}},
		"GET /v1/catalog/listings/{}/cost-estimate":              {response: ListingCost{}},
		"GET /v1/blueprints/{}/versions/{}/deploy-form":          {response: DeployForm{}},
		"POST /v1/organizations/{}/deployments:cloneFromListing": {DeployListingInput{}, Deployment{}},
		"GET /v1/reference/compute-profiles":                     {response: computeProfileList{}},
		"POST /v1/sessions":                                      {sessionCreateBody{}, sessionEnvelope{}},
		"DELETE /v1/users/me/sessions/{}":                        {},
		"POST /v1/sessions/current:refresh":                      {sessionRefreshBody{}, sessionEnvelope{}},
	}

	maps.Copy(operations, map[string]operation{
		"POST /v1/organizations/{}/desks":                          {OpenDeskInput{}, Desk{}},
		"PUT /v1/organizations/{}/desks/{}/details":                {deskDetailsInput{}, Desk{}},
		"PUT /v1/organizations/{}/desks/{}/charter":                {deskCharterInput{}, Desk{}},
		"PUT /v1/organizations/{}/desks/{}/channels":               {deskChannelsInput{}, Desk{}},
		"GET /v1/organizations/{}/hosted-agents":                   {response: hostedAgentPage{}},
		"GET /v1/organizations/{}/agents/{}/health-report":         {response: AgentHealth{}},
		"GET /v1/organizations/{}/desks/staffed-by/{}":             {response: Staffing{}},
		"GET /v1/catalog/listings":                                 {response: Page[Listing]{}},
		"GET /v1/catalog/listings:search":                          {response: Page[Listing]{}},
		"GET /v1/catalog/listings/{}":                              {response: Listing{}},
		"POST /v1/organizations/{}/environments":                   {CreateEnvironmentInput{}, Environment{}},
		"GET /v1/environments/{}":                                  {response: Environment{}},
		"PATCH /v1/environments/{}":                                {renameEnvironmentInput{}, Environment{}},
		"POST /v1/environments/{}:markAsDefault":                   {response: Environment{}},
		"POST /v1/environments/{}:archive":                         {requiredReasonInput{}, Environment{}},
		"GET /v1/organizations/{}/variables":                       {response: Page[Variable]{}},
		"POST /v1/organizations/{}/variables":                      {CreateVariableInput{}, Variable{}},
		"GET /v1/organizations/{}/variables/{}":                    {response: Variable{}},
		"PATCH /v1/organizations/{}/variables/{}":                  {UpdateVariableInput{}, Variable{}},
		"DELETE /v1/organizations/{}/variables/{}":                 {},
		"PUT /v1/organizations/{}/variables/{}/overrides/{}":       {variableOverrideInput{}, Variable{}},
		"DELETE /v1/organizations/{}/variables/{}/overrides/{}":    {},
		"GET /v1/deployments/{}/resolution":                        {response: DeploymentResolution{}},
		"GET /v1/deployments/{}/custom-domains":                    {response: Page[CustomDomain]{}},
		"POST /v1/deployments/{}/custom-domains":                   {createCustomDomainInput{}, CustomDomain{}},
		"GET /v1/custom-domains/{}":                                {response: CustomDomain{}},
		"POST /v1/custom-domains/{}:verify":                        {response: CustomDomain{}},
		"POST /v1/custom-domains/{}:retire":                        {deploymentActionInput{}, CustomDomain{}},
		"GET /v1/organizations/{}/endpoints/{}":                    {response: Endpoint{}},
		"POST /v1/organizations/{}/endpoints/{}:setAccessPolicy":   {endpointAccessInput{}, Endpoint{}},
		"POST /v1/organizations/{}/endpoints/{}:setPreviewCapture": {endpointPreviewInput{}, EndpointPreview{}},
		"POST /v1/organizations/{}/registry-credentials":           {CreateRegistryCredentialInput{}, RegistryCredential{}},
		"GET /v1/organizations/{}/registry-credentials/{}":         {response: RegistryCredential{}},
		"PATCH /v1/organizations/{}/registry-credentials/{}":       {UpdateRegistryCredentialInput{}, RegistryCredential{}},
		"POST /v1/organizations/{}/registry-credentials/{}:verify": {response: RegistryCredential{}},
		"DELETE /v1/organizations/{}/registry-credentials/{}":      {},
	})

	for collection, types := range map[volumeCollection]struct{ list, item, input any }{
		blockVolumes:  {Page[Volume]{}, Volume{}, CreateVolumeInput{}},
		sharedVolumes: {Page[SharedVolume]{}, SharedVolume{}, createSharedVolumeInput{}},
	} {
		of, one := "/v1/organizations/{}/deployments/{}/"+string(collection), "/v1/"+string(collection)+"/{}"

		operations["GET /v1/organizations/{}/"+string(collection)] = operation{response: types.list}
		operations["GET "+of] = operation{response: types.list}
		operations["POST "+of] = operation{types.input, types.item}
		operations["GET "+one] = operation{response: types.item}
		operations["DELETE "+one] = operation{}
		operations["POST "+one+":retry"] = operation{}
	}

	for collection, types := range map[string]struct{ version, usage any }{
		"components": {ComponentVersion{}, ComponentUsage{}},
		"blueprints": {BlueprintVersion{}, BlueprintUsage{}},
	} {
		inLibrary := "/v1/organizations/{}/" + collection
		one := "/v1/" + collection + "/{}"
		versions := one + "/versions"

		operations["GET "+inLibrary] = operation{response: Page[LibraryItem]{}}
		operations["POST "+inLibrary+":cloneFromListing"] = operation{cloneListingRequest{}, types.version}
		operations["GET "+one] = operation{response: LibraryItem{}}
		operations["PATCH "+one] = operation{renameLibraryItemRequest{}, LibraryItem{}}
		operations["DELETE "+one] = operation{}
		operations["POST "+inLibrary] = operation{createLineageRequest{}, types.version}
		operations["POST "+inLibrary+":validate"] = operation{validateRequest{}, SpecValidationResult{}}
		operations["GET "+versions] = operation{response: Page[VersionSummary]{}}
		operations["POST "+versions] = operation{createVersionRequest{}, types.version}
		operations["GET "+versions+"/{}"] = operation{response: types.version}
		operations["PUT "+versions+"/{}"] = operation{replaceVersionRequest{}, types.version}
		operations["POST "+versions+"/{}:publish"] = operation{response: types.version}
		operations["POST "+versions+"/{}:withdraw"] = operation{request: requiredReasonInput{}}
		operations["GET "+versions+"/{}/usage"] = operation{response: types.usage}
	}

	maps.Copy(operations, map[string]operation{
		"POST /v1/organizations/{}/hosted-agents":                     {CreateHostedAgentInput{}, HostedAgent{}},
		"GET /v1/organizations/{}/hosted-agents/{}":                   {response: HostedAgent{}},
		"PATCH /v1/organizations/{}/hosted-agents/{}":                 {UpdateHostedAgentInput{}, HostedAgent{}},
		"DELETE /v1/organizations/{}/hosted-agents/{}":                {response: HostedAgent{}},
		"POST /v1/organizations/{}/hosted-agents/{}:stop":             {response: HostedAgent{}},
		"POST /v1/organizations/{}/hosted-agents/{}:resume":           {response: HostedAgent{}},
		"POST /v1/organizations/{}/hosted-agents/{}:restart":          {response: HostedAgent{}},
		"GET /v1/organizations/{}/hosted-agents/{}/service-tokens":    {response: agentKeyList{}},
		"POST /v1/organizations/{}/hosted-agents/{}/service-tokens":   {StartingKey{}, AgentKey{}},
		"PUT /v1/organizations/{}/hosted-agents/{}/service-tokens/{}": {replaceAgentKeyInput{}, AgentKey{}},
		"GET /v1/organizations/{}/hosted-agents/{}/usage":             {response: HostedAgentUsage{}},
		"GET /v1/organizations/{}/hosted-agents/{}/cost":              {response: HostedAgentCost{}},
		"GET /v1/organizations/{}/hosted-agent-templates":             {response: hostedAgentTemplateList{}},
		"GET /v1/organizations/{}/hosted-agent-models":                {response: hostedAgentModelList{}},
		"GET /v1/hosted-agent-templates":                              {response: hostedAgentPriceList{}},
	})

	served := 0

	for path, methods := range contract.Paths {
		for method := range methods {
			served++

			if name := strings.ToUpper(method) + " " + path; !hasKey(operations, name) {
				t.Errorf("%s is in the contract file but no type is checked against it", name)
			}
		}
	}

	if served != len(operations) {
		t.Errorf("%d operations are checked, and the contract file has %d", len(operations), served)
	}

	for name, types := range operations {
		method, path, _ := strings.Cut(name, " ")

		operation, ok := contract.Paths[path][strings.ToLower(method)]
		if !ok {
			t.Errorf("%s is not in the contract file", name)

			continue
		}

		if types.request != nil {
			check := typeCheck{t: t, contract: contract, where: name + " request", sending: true}
			check.value(reflect.TypeOf(types.request), operation.RequestBody.Content[jsonBody].Schema)
		}

		for _, response := range operation.Responses {
			if types.response != nil {
				check := typeCheck{t: t, contract: contract, where: name + " response"}
				check.value(reflect.TypeOf(types.response), response.Content[jsonBody].Schema)
			}
		}
	}
}

// TestWorkRecordsMatchTheOlderContract holds work_records.go to platform-api 51.0.1,
// the last one with those routes.
func TestWorkRecordsMatchTheOlderContract(t *testing.T) {
	t.Parallel()

	const work = "/v1/organizations/{}/desks/{}/work"

	matchContractFile(t, "desk-work-contract.json", []servedOperation{
		{"get", work, nil, Page[WorkRecord]{}},
		{"post", work, TakeWorkRecordInput{}, WorkRecord{}},
		{"post", work + "/{}:end", EndWorkRecordInput{}, WorkRecord{}},
	})
}

// TestCopiedTypesMatchTheContract holds the second reading of the worklist's routes,
// with all that a sync needs of an item, to the released contract.
func TestCopiedTypesMatchTheContract(t *testing.T) {
	t.Parallel()

	const worklist = "/v1/organizations/{}/desks/{}/worklist"

	matchContractFile(t, "public-contract.json", []servedOperation{
		{"get", worklist, nil, CopiedWorklist{}},
		{"get", worklist + "/{}", nil, CopiedWorkItem{}},
	})
}

type servedOperation struct {
	method, path      string
	request, response any
}

func matchContractFile(t *testing.T, name string, operations []servedOperation) {
	t.Helper()

	contract := loadContractFile(t, name)

	for _, operation := range operations {
		served, ok := contract.Paths[operation.path][operation.method]
		if !ok {
			t.Fatalf("%s %s is not in the contract file", operation.method, operation.path)
		}

		if operation.request != nil {
			check := typeCheck{t: t, contract: contract, where: operation.path + " request", sending: true}
			check.value(reflect.TypeOf(operation.request), served.RequestBody.Content[jsonBody].Schema)
		}

		for _, response := range served.Responses {
			check := typeCheck{t: t, contract: contract, where: operation.path + " response"}
			check.value(reflect.TypeOf(operation.response), response.Content[jsonBody].Schema)
		}
	}
}

func hasKey[V any](items map[string]V, key string) bool {
	_, ok := items[key]

	return ok
}

// ownFields are filled in by this program and never sent by the platform.
var ownFields = map[string]bool{
	"SpecDiagnostic.file":         true,
	"SpecDeferredObligation.file": true,
}

// zeroIsNone are numbers that count from 1, so that 0 says there is none.
var zeroIsNone = map[string]bool{
	"DeploymentSpec.blueprintVersion": true,
	"Listing.blueprintVersion":        true,
	"Endpoint.containerPort":          true,
}

// neverNil are values this program always makes, so that an empty list is [] and not
// null.
var neverNil = map[string]bool{
	"AgentAccessReport.services":       true,
	"AgentHealthReport.conditions":     true,
	"deskChannelsInput.channels":       true,
	"deskCharterInput.successCriteria": true,
	"SentWorkLine.arguments":           true,
	"SentWorkItem.item":                true,
}

// typeCheck compares Go types with the schemas of one body.
type typeCheck struct {
	t        *testing.T
	contract *publicContract
	where    string
	// sending is true for a request: the platform is the one that decodes.
	sending bool
}

// alternatives lists the schemas a value can have, and whether it can be null.
func (c *typeCheck) alternatives(from *schema) (found []*schema, nullable bool) {
	if from.Ref != "" {
		return c.alternatives(c.contract.Components.Schemas[strings.TrimPrefix(from.Ref, "#/components/schemas/")])
	}

	parts := slices.Concat(from.AnyOf, from.OneOf, from.AllOf)
	if len(parts) == 0 {
		if from.Type == "null" {
			return nil, true
		}

		return []*schema{from}, false
	}

	for _, part := range parts {
		inner, isNull := c.alternatives(part)
		found = append(found, inner...)
		nullable = nullable || isNull
	}

	return found, nullable
}

// value checks a Go type against the schema of the value it holds.
func (c *typeCheck) value(typ reflect.Type, from *schema) {
	c.t.Helper()

	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}

	if typ.Kind() == reflect.Interface {
		return
	}

	found, _ := c.alternatives(from)
	fits := jsonTypes(typ)

	for _, part := range found {
		if part.Type != "" && !slices.Contains(fits, part.Type) {
			c.t.Errorf("%s: %s cannot hold %s", c.where, typ, part.Type)

			return
		}
	}

	switch {
	case typ.Kind() == reflect.Slice:
		for _, part := range found {
			if part.Items != nil {
				c.value(typ.Elem(), part.Items)
			}
		}
	case typ.Kind() == reflect.Struct && typ != reflect.TypeFor[APITime]():
		c.fields(typ, found)
	}
}

// jsonTypes are the JSON types a Go type decodes.
func jsonTypes(typ reflect.Type) []string {
	if typ == reflect.TypeFor[APITime]() {
		return []string{"string"}
	}

	switch typ.Kind() {
	case reflect.String:
		return []string{"string"}
	case reflect.Bool:
		return []string{"boolean"}
	case reflect.Int, reflect.Int64:
		return []string{"integer"}
	case reflect.Float64:
		return []string{"number", "integer"}
	case reflect.Slice:
		return []string{"array"}
	case reflect.Struct, reflect.Map:
		return []string{"object"}
	default:
		return nil
	}
}

// fields checks each JSON field of a struct.
func (c *typeCheck) fields(typ reflect.Type, found []*schema) {
	c.t.Helper()

	sent := map[string]bool{}

	for field := range typ.Fields() {
		name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" && field.Anonymous {
			c.fields(field.Type, found)
		}

		if name == "" || name == "-" || ownFields[typ.Name()+"."+name] {
			continue
		}

		omits := strings.Contains(options, "omit")
		sent[name] = !omits

		inner, required := property(found, name)
		if inner == nil {
			c.t.Errorf("%s: %s reads or sends %q, which the platform does not have", c.where, typ.Name(), name)

			continue
		}

		// A document is the specifications' to describe, not this contract's.
		if name == "document" {
			continue
		}

		c.null(typ.Name()+"."+name, field.Type, inner, omits, required)
		c.value(field.Type, inner)
	}

	if !c.sending {
		return
	}

	for _, part := range found {
		for _, name := range part.Required {
			if !sent[name] {
				c.t.Errorf("%s: %s does not always send %q, which the platform requires", c.where, typ.Name(), name)
			}
		}
	}
}

// property finds a field in the schemas an object can have, and whether each of
// them always has it.
func property(found []*schema, name string) (inner *schema, required bool) {
	required = true

	var parts []*schema

	for _, part := range found {
		if part.Properties[name] != nil {
			parts = append(parts, part.Properties[name])
		}

		required = required && slices.Contains(part.Required, name)
	}

	if len(parts) == 0 {
		return nil, false
	}

	return &schema{AnyOf: parts}, required
}

// null checks what a missing value means on the side that decodes.
func (c *typeCheck) null(name string, typ reflect.Type, inner *schema, omits, required bool) {
	c.t.Helper()

	_, nullable := c.alternatives(inner)

	switch typ.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		if c.sending && !omits && !nullable && !neverNil[name] {
			c.t.Errorf("%s: %s can be sent as null, which the platform refuses", c.where, name)
		}
	case reflect.Bool, reflect.Int, reflect.Int64, reflect.Float64:
		// The zero of a text or a list says "none". 0 and false are answers.
		if !c.sending && (nullable || !required) && !zeroIsNone[name] {
			c.t.Errorf("%s: %s can be null or absent, which reads as %v; use a pointer", c.where, name, reflect.Zero(typ))
		}
	default:
	}
}

// TestConstantsMatchThePublicContract: a value the platform does not have is a
// branch that never runs, or a request that is refused.
func TestConstantsMatchThePublicContract(t *testing.T) {
	t.Parallel()

	// By schema, by a schema and its field, or by a route and its query parameter.
	values := map[string][]string{
		"CatalogListingResponse.itemType":               {ListingBlueprint, ListingComponent},
		"CatalogListingResponse.category":               ListingCategories,
		"ManagedBy":                                     {ManagedByConsole},
		"FormFieldKind":                                 {FieldSubmitted},
		"CatalogListingCostEstimateResponse.rateStatus": {RatePlaceholder},
		"EndpointResponse.state":                        {EndpointStatePending, EndpointStateActive, EndpointStateDisabled},
		"EndpointResponse.visibility":                   {VisibilityPublic, VisibilityPrivate},
		"DeploymentErrorResponse.origin":                {OriginUser, OriginPlatform, OriginProvider},
		"DeploymentAllowedActionResponse.action": {
			strings.ToUpper(ActionRetry), strings.ToUpper(ActionSuspend), strings.ToUpper(ActionResume), strings.ToUpper(ActionCancel),
		},
		"RefreshScope":                                   {RefreshVariables, RefreshImages, RefreshCompute, RefreshConnections, RefreshSources},
		"ComponentType":                                  {ComponentTypeService, ComponentTypeWorker, ComponentTypeJob},
		"ValidationScope":                                {ScopeParser, ScopeStructural, ScopeDocument, ScopePublication, ScopeDeployment},
		"SpecDiagnostic.severity":                        {SeverityError, SeverityWarning},
		"ValidationStatus":                               {ValidationValid, ValidationInvalid, ValidationIncomplete},
		"ComponentStatus":                                {VersionStatusDraft, VersionStatusPublished, VersionStatusDeprecated, VersionStatusWithdrawn},
		"EnvironmentResponse.status":                     {EnvironmentStatusActive},
		"EnvironmentAccess":                              {EnvironmentAccessAll, EnvironmentAccessListed},
		"EndpointAccessResponse.mode":                    {AccessOpen, AccessRestricted},
		"SetEndpointAccessPolicyRequest.allowedViewers":  {ViewersManagers, ViewersMembers},
		"CustomDomainRegisterRequest.verificationMethod": {VerifyByTXT, VerifyByCNAME},
		"CustomDomainStatusResponse.verificationStatus":  {DomainPending, DomainVerified, DomainFailed, DomainExpired},
		"PersistentVolumeStatusResponse.phase":           {VolumeAvailable, VolumeAttached, VolumeDetaching, VolumeFailed},
		"PersistentVolumeStatusResponse.blockedReason":   {VolumeAwaitingPlacement},
		"SharedVolumeStatusResponse.phase":               {VolumeAvailable, VolumeFailed},
		"VolumeAttachmentResponse.status":                {VolumeDetached, VolumeFailed},
		"ReportedHarnessKind":                            {healthreport.HarnessClaudeCode},
		"ReporterOperatingSystem":                        {healthreport.SystemLinux, healthreport.SystemMacOS, healthreport.SystemWindows},
		"AgentWorkingState":                              {healthreport.AgentWorks, healthreport.AgentWaits, healthreport.AgentIdle, healthreport.AgentUnknown},
		"WorkItemPhase":                                  {WorkBacklog, WorkReady, WorkInProgress, WorkClosed},
		"WorkOutcome":                                    {OutcomeCompleted, OutcomeNotPlanned, OutcomeDuplicate, OutcomeHandedOff},
		"WorkCheckState":                                 {CheckOpen, CheckMet, CheckDropped},
		"/v1/organizations/{}/desks/{}/worklist phase":   {WorkInProgress, WorkBacklog, WorkReady, WorkClosed},
		"ConditionStatus":                                {healthreport.ConditionTrue, healthreport.ConditionFalse, healthreport.ConditionUnknown},
		"/v1/organizations/{}/environments status":       {EnvironmentStatusActive, EnvironmentStatusAll},
		"/v1/deployments/{}/log-entries stream":          {LogStreamRuntime, LogStreamSystem, LogStreamBuild},
	}

	for name, used := range values {
		known := ContractValues(t, name)

		for _, value := range used {
			if !slices.Contains(known, value) {
				t.Errorf("%s has no %s: it has %v", name, value, known)
			}
		}
	}
}

// TestReportsAreSentOfKindsThePlatformTakes: the platform refuses the whole report for a
// kind of harness it does not have, so each that this CLI reads has to be in the contract.
func TestReportsAreSentOfKindsThePlatformTakes(t *testing.T) {
	t.Parallel()

	known := ContractValues(t, "ReportedHarnessKind")

	for _, each := range harness.All() {
		if kind := agenthealth.ReaderOf(each.Name()).Kind(); !slices.Contains(known, kind) {
			t.Errorf("%s is reported as %s, and the platform has the kinds %v", each.Name(), kind, known)
		}
	}
}

// ContractValues are the values a schema, or a field of one, can have.
func ContractValues(t *testing.T, name string) []string {
	t.Helper()

	contract := loadContract(t)

	var from *schema

	switch owner, field, isField := strings.Cut(name, "."); {
	case strings.HasPrefix(name, "/"):
		path, parameter, _ := strings.Cut(name, " ")
		from = queryParameter(t, contract, path, parameter)
	case isField && contract.Components.Schemas[owner] != nil:
		from = contract.Components.Schemas[owner].Properties[field]
	default:
		from = contract.Components.Schemas[owner]
	}

	if from == nil {
		t.Fatalf("the contract file has no %s", name)
	}

	var known []string

	check := typeCheck{t: t, contract: contract}
	found, _ := check.alternatives(from)

	for _, part := range found {
		if part.Items != nil {
			items, _ := check.alternatives(part.Items)
			for _, item := range items {
				known = append(known, item.Enum...)
			}
		}

		known = append(known, part.Enum...)
	}

	return known
}

func queryParameter(t *testing.T, contract *publicContract, path, name string) *schema {
	t.Helper()

	for _, parameter := range contract.Paths[path]["get"].Parameters {
		if parameter.Name == name {
			return parameter.Schema
		}
	}

	t.Errorf("%s takes no %s", path, name)

	return nil
}

// TestContractIsTheCoveredRelease: the types and the list of what the CLI covers
// are held to one release.
func TestContractIsTheCoveredRelease(t *testing.T) {
	t.Parallel()

	var coverage struct {
		Source struct {
			SHA256 string `json:"sha256"`
		} `json:"source"`
	}

	readJSON(t, filepath.Join("..", "..", "contracts", "cli", "coverage.json"), &coverage)

	if got := loadContract(t).SHA256; got != coverage.Source.SHA256 {
		t.Errorf("public-contract.json is cut from %s and coverage.json from %s: run both scripts on one file", got, coverage.Source.SHA256)
	}
}
