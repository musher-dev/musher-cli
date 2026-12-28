package configure

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

// runAgainst runs a whole command line against a scripted API.
var runAgainst = clitest.Against(func(service clitest.Service) []*cobra.Command {
	factory := kit.Factory{Service: service}

	return []*cobra.Command{NewEnvironment(factory), NewVariable(factory), NewCustomDomain(factory), NewEndpoint(factory), NewVolume(factory), NewSharedVolume(factory), NewRegistryCredential(factory)}
})
