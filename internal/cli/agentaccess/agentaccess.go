// Package agentaccess makes `musher agent access-report`, with which an agent says what it
// reaches. It reads the one file it is given, and nothing else of the machine.
package agentaccess

import (
	"context"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// accessReported is what comes of a report.
type accessReported struct {
	ReportedAt  client.APITime `json:"reportedAt"`
	Services    int            `json:"services"`
	Suggestions int            `json:"suggestions"`
}

// New makes `musher agent access-report`.
func New(factory kit.Factory) *cobra.Command {
	return meta.NeedsOffering(kit.NewNounCmd("access-report", "Say what an agent reaches",
		`Say what the agent that is signed in here reaches, and what access would help it.

Members of the organization read it on the agent's page, as the agent's own words.
Musher checks none of it, and it gives the agent nothing.`,
		newUpdateCmd(factory)), meta.OfferingAccessReports)
}

func newUpdateCmd(factory kit.Factory) *cobra.Command {
	var file string

	return kit.NewActionCmd(factory, &kit.ActionSpec[*accessReported]{
		Use:   "update",
		Short: "Say what this agent reaches, in place of what it said before",
		Long: `Say which services this agent reaches, which of them do not work, and what access
would help it. This takes the place of everything the agent said before, so a
service that is left out is gone from its page.

Run it signed in as the agent. Nobody else can speak for it. The file is YAML or
JSON:

  services:                     every service it reaches, or [] for none
    - system: github            the service's key
      name: GitHub              what people call it
      state: WORKING            or NOT_WORKING, with problem: why
      credential: GH_TOKEN      the name of the credential, never its value
      access:
        - resource: acme/site
          accessLevel: READ_AND_CHANGE
          basis: TRIED          or SYSTEM_SAID, or ASSUMED
  suggestions:                  access that would help, if any
    - system: linear
      name: Linear
      resource: The Web project
      reason: To read the tickets it works on
      impact: WOULD_HELP        or BLOCKED

Never write a credential into it. Musher refuses a report with text that looks like
one, and keeps what it had. What Musher finds wrong is listed with its place in the
file.`,
		Example: `  musher agent access-report update --file access.yaml
  my-access-check | musher agent access-report update --file -`,
		Operations: []string{"list_organizations", "report_agent_access"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&file, "file", "", "File with the report, or - for standard input")
		},
		Check: func() error {
			if file == "" {
				return clierrors.UsageFailure("Say which file has the report", "Give it with --file, or - for standard input")
			}

			return nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*accessReported, error) {
			read, err := readAccessReport(file)
			if err != nil {
				return nil, err
			}

			receipt, err := c.ReportAgentAccess(ctx, read.report, read.place)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			read.said.ReportedAt = receipt.ReportedAt

			return &read.said, nil
		},
		Text: func(out *output.Writer, said *accessReported) {
			out.Success("Musher has what this agent reaches: %s, and %s",
				counted(said.Services, "service"), counted(said.Suggestions, "suggestion"))
		},
	})
}

func counted(count int, what string) string {
	if count != 1 {
		what += "s"
	}

	return strconv.Itoa(count) + " " + what
}

// accessFile is a report as its file has it.
type accessFile struct {
	report *client.AgentAccessReport
	said   accessReported
	place  func(pointer string) string
}

// readAccessReport reads a report, and refuses a file that is none before anything leaves
// this machine: somebody may have named another file, such as one with settings. What an
// entry holds is Musher's to check. A refusal repeats none of the text.
func readAccessReport(file string) (*accessFile, error) {
	text, err := kit.ReadValue(file)
	if err != nil {
		return nil, err
	}

	read, found := document.Parse(file, []byte(text))
	if read == nil {
		place := wording.Printable(file)
		if len(found) > 0 && found[0].Line > 0 {
			place += ":" + strconv.Itoa(found[0].Line)
		}

		return nil, clierrors.New(clierrors.ExitInvalidSpec, "Could not read "+place+" as YAML or JSON, so nothing was sent")
	}

	members, isObject := read.Value().(map[string]any)
	if !isObject {
		return nil, noAccessReport(file, "it is no object with services")
	}

	for name := range members {
		if name != "services" && name != "suggestions" {
			return nil, noAccessReport(file, "beside services and suggestions it has something else")
		}
	}

	services, hasServices := members["services"].([]any)
	if !hasServices {
		return nil, noAccessReport(file, "services has to be a list, or [] for none")
	}

	suggestions, hasSuggestions := members["suggestions"].([]any)
	if _, isThere := members["suggestions"]; isThere && !hasSuggestions {
		return nil, noAccessReport(file, "suggestions has to be a list")
	}

	return &accessFile{
		report: &client.AgentAccessReport{Services: services, Suggestions: suggestions},
		said:   accessReported{Services: len(services), Suggestions: len(suggestions)},
		place: func(pointer string) string {
			at := read.Position(pointer)

			return wording.Printable(file) + ":" + strconv.Itoa(at.Line) + ":" + strconv.Itoa(at.Column) + " " + wording.Printable(pointer)
		},
	}, nil
}

func noAccessReport(file, why string) *clierrors.CLIError {
	return clierrors.New(clierrors.ExitInvalidSpec, wording.Printable(file)+" is no access report, so nothing was sent: "+why).
		WithHint("See 'musher agent access-report update --help' for what goes into one")
}
