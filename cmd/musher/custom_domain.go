package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// customHostname is what the platform takes as a hostname.
var customHostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// What --verify-by takes. The platform also knows a file served over HTTP, and does
// not say what must be in it.
var domainProofs = map[string]string{"txt": client.VerifyByTXT, "cname": client.VerifyByCNAME}

// findsCustomDomain are the operations that finding a custom domain calls.
var findsCustomDomain = also(findsDeployment, "list_deployment_custom_domains", "get_custom_domain")

func newCustomDomainCmd() *cobra.Command {
	return newNounCmd("custom-domain", "Manage hostnames of your own for an app",
		`List, get, create, verify and delete custom domains.

A custom domain is a hostname of your own, such as shop.example.com, for a
deployment. You prove that it is yours with a DNS record.

`+platform.DomainsNotServedYet+`.`,
		newCustomDomainListCmd(), newCustomDomainGetCmd(), newCustomDomainCreateCmd(), newCustomDomainVerifyCmd(),
		newCustomDomainDeleteCmd())
}

func newCustomDomainListCmd() *cobra.Command {
	return newListCmd(&listSpec[*platform.DomainInfo]{
		Use:          "list",
		Short:        "List a deployment's custom domains",
		Example:      `  musher custom-domain list --deployment shop`,
		Operations:   also(findsDeployment, "list_deployment_custom_domains"),
		OfDeployment: true,
		OnDeployment: true,
		Things:       "custom domains",
		Empty:        "No custom domains. Add one with 'musher custom-domain create <hostname>'.",
		Columns: []column[*platform.DomainInfo]{
			{Title: "HOSTNAME", Value: func(d **platform.DomainInfo) string { return (*d).Hostname }},
			{Title: "STATUS", Value: func(d **platform.DomainInfo) string { return (*d).Status }},
			{Title: "VERIFICATION", Value: func(d **platform.DomainInfo) string { return (*d).Verification }},
			{Title: "CHECKED", Value: func(d **platform.DomainInfo) string { return formatTimestamp((*d).LastCheckedAt) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[*platform.DomainInfo], error) {
			return c.ListCustomDomains(ctx, c.Target, page)
		},
	})
}

func newCustomDomainGetCmd() *cobra.Command {
	return newGetCmd(&getSpec[*platform.DomainInfo]{
		Use:   "get <hostname>",
		Short: "Get a custom domain and the DNS records it needs",
		Long: `Get a custom domain of a deployment, and the DNS records that prove it is yours. With
an ID in place of the hostname, no deployment is needed.`,
		Example:      `  musher custom-domain get shop.example.com --deployment shop`,
		Operations:   findsCustomDomain,
		OfDeployment: true,
		OnDeployment: true,
		ByID:         true,
		Fetch: func(ctx context.Context, c *call) (*platform.DomainInfo, error) {
			return c.GetCustomDomain(ctx, c.Target, c.Name)
		},
		Text: func(out *output.Writer, domain *platform.DomainInfo) {
			writeFields(out, [][2]string{
				{"Hostname", domain.Hostname},
				{"ID", domain.ID},
				{"Status", domain.Status},
				{"Verification", domain.Verification},
				{"Checked", formatTimestamp(domain.LastCheckedAt)},
				{"Verified", formatTimestamp(domain.VerifiedAt)},
			})

			if len(domain.Records) > 0 {
				fmt.Fprintln(out.Out, "\nDNS records")
				writeRecords(out, domain.Records)
			}
		},
	})
}

// writeRecords writes the DNS records to add, as a table to copy from.
func writeRecords(out *output.Writer, records []client.DNSRecord) {
	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "TYPE\tNAME\tVALUE")

	for _, record := range records {
		fmt.Fprintf(writer, "%s\t%s\t%s\n", record.Type, record.Name, record.Value)
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us
}

func newCustomDomainCreateCmd() *cobra.Command {
	var (
		proof      string
		deployment string
	)

	return newActionCmd(&actionSpec[*platform.DomainInfo]{
		Use:   "create <hostname>",
		Short: "Add a hostname of your own to a deployment",
		Long: `Add a hostname of your own to a deployment. The DNS records that prove it is yours go
to stdout. Add them where the domain is managed, and then run
'musher custom-domain verify'.

` + platform.DomainsNotServedYet + `.`,
		Example:      `  musher custom-domain create shop.example.com --deployment shop`,
		Operations:   also(findsDeployment, "register_custom_domain"),
		OfDeployment: true,
		OnDeployment: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&proof, "verify-by", "txt", "Kind of DNS record that proves it is yours: txt or cname")
		},
		Check: func() error {
			if proof = strings.ToLower(proof); domainProofs[proof] == "" {
				return usageFailure("--verify-by does not take "+proof, "Use txt or cname")
			}

			return nil
		},
		Run: func(ctx context.Context, c *call) (*platform.DomainInfo, error) {
			hostname := strings.ToLower(strings.TrimSuffix(c.Name, "."))
			if !customHostname.MatchString(hostname) {
				return nil, usageFailure(c.Name+" is not a hostname",
					"Give only the name, such as shop.example.com, with no https:// and no wildcard")
			}

			deployment = c.Target.Name()

			return c.CreateCustomDomain(ctx, c.Target, hostname, domainProofs[proof])
		},
		Text: func(out *output.Writer, domain *platform.DomainInfo) {
			out.Success("Added %s to %s", domain.Hostname, deployment)
			out.Info("Add this where the domain is managed:")
			writeRecords(out, domain.Records)
			out.Info("Then check it with 'musher custom-domain verify %s --deployment %s'", domain.Hostname, deployment)
			out.Warning("%s", platform.DomainsNotServedYet)
		},
	})
}

// domainNarrator tells a person that a check goes on.
type domainNarrator struct{ out *output.Writer }

// Checking implements platform.DomainEvents.
func (n domainNarrator) Checking(domain *platform.DomainInfo) {
	n.out.Info("Checking the DNS records of %s", domain.Hostname)
	n.out.Muted("  Ctrl-C stops the wait, not the check")
	n.out.Warning("%s", platform.DomainsNotServedYet)
}

func newCustomDomainVerifyCmd() *cobra.Command {
	return newActionCmd(&actionSpec[*platform.DomainInfo]{
		Use:   "verify <hostname>",
		Short: "Check the DNS records of a custom domain",
		Long: `Ask Musher to look for the DNS records of a custom domain again, and wait for how that
goes. It fails when the check does, and lists the records Musher expects.
--no-wait returns at once.

` + platform.DomainsNotServedYet + `.`,
		Example:      `  musher custom-domain verify shop.example.com --deployment shop --timeout 5m`,
		Operations:   also(findsCustomDomain, "verify_custom_domain"),
		OfDeployment: true,
		OnDeployment: true,
		ByID:         true,
		Rolls:        true,
		Run: func(ctx context.Context, c *call) (*platform.DomainInfo, error) {
			domain, err := c.GetCustomDomain(ctx, c.Target, c.Name)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			return c.VerifyCustomDomain(ctx, domain, c.Wait, domainNarrator{c.Out})
		},
		Text: func(out *output.Writer, domain *platform.DomainInfo) {
			if domain.Verification == client.DomainVerified {
				out.Success("%s is verified", domain.Hostname)

				return
			}

			out.Success("Asked for a check of %s", domain.Hostname)
			out.Info("See how it went with 'musher custom-domain get %s'", domain.ID)
			out.Warning("%s", platform.DomainsNotServedYet)
		},
	})
}

func newCustomDomainDeleteCmd() *cobra.Command {
	var (
		reason string
		found  *platform.DomainInfo
	)

	return newActionCmd(&actionSpec[*platform.DomainInfo]{
		Use:   "delete <hostname>",
		Short: "Take a custom domain off a deployment",
		Long: `Delete a custom domain. The deployment goes on running at its Musher address. To add
the hostname again you need new DNS records.`,
		Example:      `  musher custom-domain delete shop.example.com --deployment shop`,
		Operations:   also(findsCustomDomain, "retire_custom_domain"),
		OfDeployment: true,
		OnDeployment: true,
		ByID:         true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&reason, "reason", "", "Why, for the audit log")
		},
		Confirm: func(ctx context.Context, c *call) (confirmation, error) {
			var err error
			if found, err = c.GetCustomDomain(ctx, c.Target, c.Name); err != nil {
				return confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			from := ""
			if c.Target != nil {
				from = " from " + c.Target.Name() + " (" + c.Target.Where() + ")"
			}

			return confirmation{
				Question: "Delete the custom domain " + found.Hostname + from + "? To add it again you need new DNS records.",
			}, nil
		},
		Run: func(ctx context.Context, c *call) (*platform.DomainInfo, error) {
			return c.DeleteCustomDomain(ctx, found, strings.TrimSpace(reason))
		},
		Text: func(out *output.Writer, domain *platform.DomainInfo) {
			out.Success("Deleted the custom domain %s", domain.Hostname)
			out.Info("You can now remove its DNS records")
		},
	})
}
