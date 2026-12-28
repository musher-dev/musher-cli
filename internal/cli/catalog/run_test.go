package catalog

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

// runAgainst runs a whole command line against a scripted API.
var runAgainst = clitest.Against(func(service clitest.Service) []*cobra.Command {
	factory := kit.Factory{Service: service}

	return []*cobra.Command{NewListing(factory), NewBlueprint(factory), NewComponent(factory)}
})
