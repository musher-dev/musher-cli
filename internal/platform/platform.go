// Package platform holds the use cases of the platform's resources: what
// `musher deployment list` or a screen of the interactive UI does, without how it
// is asked for or shown.
//
// There is one file per resource. A use case takes typed input and returns a
// typed result, and an error is a CLIError with its exit code. It owns looking up
// the organization and a name, paging, defaults, waiting and what an API failure
// means. It prints nothing and knows no flags: progress is reported through
// Events.
package platform

import (
	"sync"

	"github.com/musher-dev/musher-cli/internal/client"
)

// API is the slice of the platform API the use cases call. *client.Client
// satisfies it.
//
// It is one small interface per resource. A test's fake embeds the interface of
// what it does not script, so that a new resource breaks no fake.
type API interface {
	OrganizationAPI
	EnvironmentAPI
	EnvironmentChangeAPI
	VariableAPI
	VolumeAPI
	SharedVolumeAPI
	RegistryCredentialAPI
	CustomDomainAPI
	EndpointAPI
	DeploymentAPI
	LogAPI
	OperateAPI
	CredentialAPI
	ReplicaAPI
	AgentAPI
	AgentAccessAPI
	AgentSpecAPI
	AgentDeployAPI
	AgentHostAPI
	AgentSetupAPI
	AgentOverviewAPI
	HostedAgentAPI
	DeskAPI
	DeskSetupAPI
	DeskWriterAPI
	CatalogAPI
	LibraryAPI
}

// PageInput selects the part of a list to read.
type PageInput struct {
	// Limit is how many items to read, over as many pages as that takes. 0 reads
	// all of them.
	Limit int
	// Cursor is where an earlier list stopped.
	Cursor string
}

// Scope is the organization and environment asked for: a name, a handle or slug,
// or an ID. Empty takes the default.
type Scope struct {
	Organization string
	Environment  string
}

// Service runs the use cases in one scope. It looks the organization up once.
type Service struct {
	api   API
	scope Scope

	mu           sync.Mutex
	organization *client.Organization
}

// New returns the use cases of a scope.
func New(api API, scope Scope) *Service {
	return &Service{api: api, scope: scope}
}
