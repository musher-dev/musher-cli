package configure

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// findsRegistryCredential are the operations that finding a credential calls.
var findsRegistryCredential = []string{"list_organizations", "get_registry_credential", "list_registry_credentials"}

// NewRegistryCredential makes `musher registry-credential`.
func NewRegistryCredential(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("registry-credential", "Manage the logins that pull private images",
		`List, get, create, update, verify and delete registry credentials.

A registry credential is a username and a password or token for one registry, such
as ghcr.io. Musher signs in with it when a deployment pulls a private image from
there. A registry has one credential at most.`,
		newRegistryCredentialListCmd(factory), newRegistryCredentialGetCmd(factory), newRegistryCredentialCreateCmd(factory),
		newRegistryCredentialUpdateCmd(factory), newRegistryCredentialVerifyCmd(factory), newRegistryCredentialDeleteCmd(factory))
}

func newRegistryCredentialListCmd(factory kit.Factory) *cobra.Command {
	search := ""

	return kit.NewListCmd(factory, &kit.ListSpec[client.RegistryCredential]{
		Use:        "list",
		Short:      "List registry credentials, without their passwords",
		Example:    `  musher registry-credential list`,
		Operations: []string{"list_organizations", "list_registry_credentials"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&search, "search", "", "Only the ones whose registry or name contains this")
		},
		Things: "registry credentials",
		Empty:  "No registry credentials. Store one with 'musher registry-credential create <registry>'.",
		Columns: []kit.Column[client.RegistryCredential]{
			{Title: "REGISTRY", Value: func(r *client.RegistryCredential) string { return r.RegistryHost }},
			{Title: "NAME", Value: func(r *client.RegistryCredential) string { return r.DisplayName }},
			{Title: "USERNAME", Value: func(r *client.RegistryCredential) string { return r.Username }},
			{Title: "STATUS", Value: func(r *client.RegistryCredential) string { return r.VerificationStatus }},
			{Title: "CHECKED", Value: func(r *client.RegistryCredential) string { return wording.FormatTimestamp(r.LastVerifiedAt.Time) }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.RegistryCredential], error) {
			return c.ListRegistryCredentials(ctx, platform.ListRegistryCredentialsInput{PageInput: page, Search: search})
		},
	})
}

func newRegistryCredentialGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*client.RegistryCredential]{
		Use:   "get <credential>",
		Short: "Get a registry credential, without its password",
		Long: `Get a registry credential by its registry, name or ID, and how the last sign-in with
it went. Its password is never shown.`,
		Example:    `  musher registry-credential get ghcr.io`,
		Operations: findsRegistryCredential,
		Fetch: func(ctx context.Context, c *kit.Call) (*client.RegistryCredential, error) {
			return c.GetRegistryCredential(ctx, c.Name)
		},
		Text: func(out *output.Writer, credential *client.RegistryCredential) {
			fields := [][2]string{
				{"Registry", credential.RegistryHost},
				{"Name", credential.DisplayName},
				{"ID", credential.ID},
				{"Username", credential.Username},
				{"Password", secretText},
				{"Status", credential.VerificationStatus},
			}

			if credential.VerificationStatus == client.RegistryFailed {
				reason, _ := platform.RegistryProblem(credential)
				fields = append(fields, [2]string{"Problem", reason})
			}

			kit.WriteFields(out, append(fields,
				[2]string{"Checked", wording.FormatTimestamp(credential.LastVerifiedAt.Time)},
				[2]string{"Created", wording.FormatTimestamp(credential.CreatedAt.Time)}))
		},
	})
}

const passwordFileFlag = "--password-file"

// readPassword reads the password for a registry: from a file, standard input or a
// hidden prompt.
func readPassword(out *output.Writer, host, path string) (string, error) {
	source := &kit.ValueSource{What: "The password or token for " + host, Secret: true, Path: path, Flag: passwordFileFlag}

	return source.Read(kit.NewValuePrompter(out))
}

func newRegistryCredentialCreateCmd(factory kit.Factory) *cobra.Command {
	var (
		input client.CreateRegistryCredentialInput
		path  string
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.RegistryCredential]{
		Use:   "create <registry>",
		Short: "Store a login for a registry",
		Long: `Store the login for a registry, given as its host, such as ghcr.io. Musher signs in
with it at once and says whether that works. It keeps the login either way.

You are asked for the password, or give it with --password-file. Use a token that
can only pull images where the registry has them.`,
		Example: `  musher registry-credential create ghcr.io --username acme
  gh auth token | musher registry-credential create ghcr.io --username acme --password-file -`,
		Operations: []string{"list_organizations", "create_registry_credential"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&input.Username, "username", "", "Account to sign in as (required)")
			set.StringVar(&path, "password-file", "", "File to read the password from, or - for standard input")
			set.StringVar(&input.DisplayName, "name", "", "Name for people to read (default: the registry)")
		},
		Check: func() error {
			if input.Username = strings.TrimSpace(input.Username); input.Username == "" {
				return clierrors.UsageFailure("--username is needed", "Give the account or robot name that the password belongs to")
			}

			return nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.RegistryCredential, error) {
			if c.Name == "" || strings.ContainsAny(c.Name, "/@ ") {
				return nil, clierrors.UsageFailure(c.Name+" is not the host of a registry",
					"Give only the host, and a port if it has one, such as ghcr.io or registry.example.com:5000")
			}

			input.RegistryHost = c.Name
			if input.DisplayName = strings.TrimSpace(input.DisplayName); input.DisplayName == "" {
				input.DisplayName = c.Name
			}

			var err error
			if input.Secret, err = readPassword(c.Out, c.Name, path); err != nil {
				return nil, err
			}

			return c.CreateRegistryCredential(ctx, &input)
		},
		Text: storedCredential("Stored the credential for"),
	})
}

// storedCredential says that a credential was stored, and whether it works.
func storedCredential(done string) func(*output.Writer, *client.RegistryCredential) {
	return func(out *output.Writer, credential *client.RegistryCredential) {
		out.Success("%s %s", done, credential.RegistryHost)

		switch credential.VerificationStatus {
		case client.RegistryVerified:
			out.Muted("  The registry accepts it")
		case client.RegistryFailed:
			reason, hint := platform.RegistryProblem(credential)
			out.Warning("It does not work yet: %s", reason)
			out.Info("%s", hint)
		default:
			out.Info("See whether it works with 'musher registry-credential verify %s'", credential.RegistryHost)
		}
	}
}

func newRegistryCredentialUpdateCmd(factory kit.Factory) *cobra.Command {
	var (
		input client.UpdateRegistryCredentialInput
		path  string
		ask   bool
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.RegistryCredential]{
		Use:   "update <credential>",
		Short: "Change the password, username or name of a registry credential",
		Long: `Change a registry credential. Whatever you leave out stays. A new username or
password is tried at once, and the command says whether it works.

--password asks for a new password, and --password-file reads it. The registry
itself never changes: for another one, create another credential.`,
		Example: `  musher registry-credential update ghcr.io --password
  musher registry-credential update ghcr.io --username robot --password-file token.txt`,
		Operations: kit.Also(findsRegistryCredential, "update_registry_credential"),
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&input.Username, "username", "", "New account to sign in as")
			set.BoolVar(&ask, "password", false, "Ask for a new password")
			set.StringVar(&path, "password-file", "", "File to read the new password from, or - for standard input")
			set.StringVar(&input.DisplayName, "name", "", "New name for people to read")
		},
		Check: func() error {
			input.Username, input.DisplayName = strings.TrimSpace(input.Username), strings.TrimSpace(input.DisplayName)

			switch {
			case ask && path != "":
				return clierrors.UsageFailure("--password and --password-file cannot be used together", "Give the password once")
			case input == (client.UpdateRegistryCredentialInput{}) && !ask && path == "":
				return clierrors.UsageFailure("Nothing to change", "Give --password, --password-file, --username or --name")
			default:
				return nil
			}
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.RegistryCredential, error) {
			credential, err := c.GetRegistryCredential(ctx, c.Name)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			if ask || path != "" {
				if input.Secret, err = readPassword(c.Out, credential.RegistryHost, path); err != nil {
					return nil, err
				}
			}

			return c.UpdateRegistryCredential(ctx, credential, input)
		},
		Text: storedCredential("Changed the credential for"),
	})
}

func newRegistryCredentialVerifyCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.RegistryCredential]{
		Use:   "verify <credential>",
		Short: "Check that a registry accepts its credential",
		Long: `Sign in to the registry with the stored credential, and fail if that does not work.
It takes a few seconds.`,
		Example:    `  musher registry-credential verify ghcr.io`,
		Operations: kit.Also(findsRegistryCredential, "verify_registry_credential"),
		Run: func(ctx context.Context, c *kit.Call) (*client.RegistryCredential, error) {
			return c.VerifyRegistryCredential(ctx, c.Name)
		},
		Text: func(out *output.Writer, credential *client.RegistryCredential) {
			out.Success("%s accepts the credential of %s", credential.RegistryHost, credential.Username)
		},
	})
}

func newRegistryCredentialDeleteCmd(factory kit.Factory) *cobra.Command {
	var found *client.RegistryCredential

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.RegistryCredential]{
		Use:   "delete <credential>",
		Short: "Delete a registry credential",
		Long: `Delete a registry credential. What runs goes on running. The next time a deployment
pulls a private image from that registry, it fails.

Musher cannot say which deployments those are.`,
		Example:    `  musher registry-credential delete ghcr.io`,
		Operations: kit.Also(findsRegistryCredential, "delete_registry_credential"),
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			var err error
			if found, err = c.GetRegistryCredential(ctx, c.Name); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			return kit.Confirmation{Question: "Delete the credential of " + found.Username + " for " + found.RegistryHost +
				"? Deployments can no longer pull private images from there. Musher cannot say which ones do."}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.RegistryCredential, error) {
			return c.DeleteRegistryCredential(ctx, found)
		},
		Text: func(out *output.Writer, credential *client.RegistryCredential) {
			out.Success("Deleted the credential for %s", credential.RegistryHost)
		},
	})
}
