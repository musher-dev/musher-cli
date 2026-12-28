package machine

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/doctor"
	"github.com/musher-dev/musher-cli/internal/output"
)

// doctorReport is what `musher doctor` found.
type doctorReport struct {
	Checks   []doctor.Result `json:"checks"`
	Passed   int             `json:"passed"`
	Failed   int             `json:"failed"`
	Warnings int             `json:"warnings"`
	// RetiredKeys are settings in config.yaml that nothing reads any more.
	RetiredKeys []string `json:"retiredKeys"`
}

// NewDoctor makes `musher doctor`. The program adds the checks of what it alone can do.
func NewDoctor(factory kit.Factory, added ...doctor.NamedCheck) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*doctorReport]{
		Use:   "doctor",
		Short: "Diagnose common issues",
		Long: `Run diagnostic checks to identify configuration and connectivity issues.

Checks performed:
  - Directory structure and permissions
  - Configuration file validity
  - Credential file security
  - API connectivity and response time
  - Authentication status
  - CLI version
  - Build engine, image store and registry credentials`,
		Example:    `  musher doctor`,
		Operations: []string{"list_organizations"},
		// It says what is wrong with signing in, and so cannot depend on it.
		Local: true,
		Fetch: func(ctx context.Context, _ *kit.Call) (*doctorReport, error) {
			report := &doctorReport{
				Checks:      doctor.New(added...).Run(ctx),
				RetiredKeys: append([]string{}, config.FromContext(ctx).UnrecognizedKeys()...),
			}
			report.Passed, report.Failed, report.Warnings = doctor.Summary(report.Checks)

			return report, nil
		},
		Text: renderDoctorReport,
	})
}

func renderDoctorReport(out *output.Writer, report *doctorReport) {
	out.Println("Musher Doctor")
	out.Println("=============")
	out.Println()

	doctor.RenderResults(report.Checks, out.Print, out.Success, out.Warning, out.Failure, out.Muted)
	reportRetiredConfigKeys(out, report.RetiredKeys)

	out.Println()
	out.Print("%d passed", report.Passed)

	if report.Failed > 0 {
		out.Print(", %d failed", report.Failed)
	}

	if report.Warnings > 0 {
		out.Print(", %d warning(s)", report.Warnings)
	}

	out.Println()
}

// reportRetiredConfigKeys tells the user when config.yaml still holds keys this
// version no longer reads, so their removal is explained rather than silent.
func reportRetiredConfigKeys(out *output.Writer, stale []string) {
	if len(stale) == 0 {
		return
	}

	out.Println()
	out.Warning("Your config contains %d key(s) this version no longer uses:", len(stale))

	for _, key := range stale {
		if reason, ok := config.RetiredKeyReason(key); ok {
			out.Muted("  %s — %s", key, reason)
		} else {
			out.Muted("  %s", key)
		}
	}

	out.Muted("  These are ignored and safe to delete.")
}
