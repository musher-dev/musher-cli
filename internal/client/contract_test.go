package client

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// contractFields is a tree of field names; a leaf is nil.
type contractFields map[string]contractFields

// TestTypesMatchThePublicContract holds every type this package reads or sends
// to the fields of a released platform-api. Hand-written fixtures cannot: they
// go on repeating a field the platform has dropped, and Go decodes a missing
// field to its zero value without a word.
//
// testdata/public-contract.json is written by scripts/public_contract.py.
func TestTypesMatchThePublicContract(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("testdata", "public-contract.json"))
	if err != nil {
		t.Fatal(err)
	}

	var contract struct {
		Operations map[string]struct {
			Request  contractFields `json:"request"`
			Response contractFields `json:"response"`
		} `json:"operations"`
	}

	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}

	type operation struct{ request, response any }

	operations := map[string]operation{
		"GET /v1/organizations":                                 {response: Page[Organization]{}},
		"GET /v1/organizations/{}/deployments":                  {response: Page[Deployment]{}},
		"GET /v1/organizations/{}/deployments:byName":           {response: Deployment{}},
		"POST /v1/organizations/{}/deployments:deployBlueprint": {DeployBlueprintInput{}, Deployment{}},
		"GET /v1/organizations/{}/deployments/{}/endpoints": {response: struct {
			Data []Endpoint `json:"data"`
		}{}},
		"GET /v1/organizations/{}/environments":                  {response: Page[Environment]{}},
		"GET /v1/organizations/{}/registry-credentials":          {response: Page[RegistryCredential]{}},
		"GET /v1/organizations/{}/desks":                         {response: Page[DeskSummary]{}},
		"GET /v1/organizations/{}/desks/{}":                      {response: Desk{}},
		"POST /v1/organizations/{}/desks/{}/staffings":           {staffDeskInput{}, Staffing{}},
		"POST /v1/organizations/{}/desks/{}/staffings/{}:end":    {response: Staffing{}},
		"GET /v1/organizations/{}/desk-staffings/mine":           {response: Page[Staffing]{}},
		"GET /v1/organizations/{}/desks/{}/work":                 {response: Page[WorkRecord]{}},
		"POST /v1/organizations/{}/desks/{}/work":                {TakeWorkInput{}, WorkRecord{}},
		"POST /v1/organizations/{}/desks/{}/work/{}:end":         {EndWorkInput{}, WorkRecord{}},
		"GET /v1/deployments/{}":                                 {response: Deployment{}},
		"POST /v1/deployments/{}:update":                         {DeploymentUpdateInput{}, Deployment{}},
		"POST /v1/deployments/{}:redeploy":                       {deploymentActionInput{}, Deployment{}},
		"POST /v1/deployments/{}:rollback":                       {deploymentRollbackInput{}, Deployment{}},
		"GET /v1/deployments/{}/replicas":                        {response: replicaList{}},
		"GET /v1/deployments/{}/activity":                        {response: Page[Activity]{}},
		"GET /v1/deployments/{}/log-entries":                     {response: Page[LogEntry]{}},
		"GET /v1/reference/compute-profiles":                     {response: computeProfileList{}},
		"POST /v1/sessions":                                      {sessionCreateBody{}, sessionEnvelope{}},
		"POST /v1/sessions/current:refresh":                      {sessionRefreshBody{}, sessionEnvelope{}},
		"GET /v1/catalog/listings:bySlug":                        {response: Listing{}},
		"GET /v1/catalog/listings/{}/cost-estimate":              {response: ListingCost{}},
		"GET /v1/blueprints/{}/versions/{}/deploy-form":          {response: DeployForm{}},
		"POST /v1/organizations/{}/deployments:cloneFromListing": {DeployListingInput{}, Deployment{}},
	}

	for collection, types := range map[string]struct{ lineage, version any }{
		"components": {Page[Component]{}, ComponentVersion{}},
		"blueprints": {Page[Blueprint]{}, BlueprintVersion{}},
	} {
		inLibrary := "/v1/organizations/{}/" + collection
		versions := "/v1/" + collection + "/{}/versions"

		operations["GET "+inLibrary] = operation{response: types.lineage}
		operations["POST "+inLibrary] = operation{createLineageRequest{}, types.version}
		operations["POST "+inLibrary+":validate"] = operation{validateRequest{}, SpecValidationResult{}}
		operations["GET "+versions] = operation{response: Page[VersionSummary]{}}
		operations["POST "+versions] = operation{createVersionRequest{}, types.version}
		operations["GET "+versions+"/{}"] = operation{response: types.version}
		operations["PUT "+versions+"/{}"] = operation{replaceVersionRequest{}, types.version}
		operations["POST "+versions+"/{}:publish"] = operation{response: types.version}
	}

	for name := range contract.Operations {
		if _, ok := operations[name]; !ok {
			t.Errorf("%s is in the contract file but no type is checked against it", name)
		}
	}

	for name, types := range operations {
		served, ok := contract.Operations[name]
		if !ok {
			t.Errorf("%s is not in the contract file", name)

			continue
		}

		if types.request != nil {
			checkFields(t, name+" request", reflect.TypeOf(types.request), served.Request)
		}

		checkFields(t, name+" response", reflect.TypeOf(types.response), served.Response)
	}
}

// ownFields are filled in by this program and never sent by the platform.
var ownFields = map[string]bool{
	"SpecDiagnostic.file":         true,
	"SpecDeferredObligation.file": true,
}

// checkFields reports each JSON field of a type that the contract lacks.
func checkFields(t *testing.T, where string, typ reflect.Type, served contractFields) {
	t.Helper()

	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}

	if typ.Kind() != reflect.Struct {
		return
	}

	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		// A document is the specifications' to describe, not this contract's.
		if name == "" || name == "-" || name == "document" || ownFields[typ.Name()+"."+name] {
			continue
		}

		inner, ok := served[name]
		if !ok {
			t.Errorf("%s: %s reads or sends %q, which the platform does not have", where, typ.Name(), name)

			continue
		}

		checkFields(t, where, field.Type, inner)
	}
}
