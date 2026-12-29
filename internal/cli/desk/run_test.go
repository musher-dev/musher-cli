package desk

import (
	"os"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

// runAgainst runs a whole command line against a scripted API.
var runAgainst = clitest.Against(func(service clitest.Service) []*cobra.Command {
	factory := kit.Factory{Service: service}

	return []*cobra.Command{New(factory)}
})

// TestMain keeps the tests away from the worklists of whoever runs them.
func TestMain(m *testing.M) { os.Exit(runApart(m)) }

func runApart(m *testing.M) int {
	home, err := os.MkdirTemp("", "musher-desk")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)

	if err := os.Setenv("MUSHER_DATA_HOME", home); err != nil {
		panic(err)
	}

	return m.Run()
}
