package configure

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// What the platform takes as the name, the mount path and the size of a volume.
var (
	volumeName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])$`)
	volumeMount = regexp.MustCompile(`^/[A-Za-z0-9_./-]{1,254}$`)
)

const largestVolume = 16384

// volumeNoun is one of the two nouns, volume and shared-volume. Their commands are
// the same but for these words and operations.
type volumeNoun struct {
	kind platform.VolumeKind
	// finds are the operations that finding one calls, and the others what the
	// commands do.
	finds, creates            []string
	deletes, retries          string
	short, long               string
	createLong, deleteLong    string
	readyText, deleteQuestion string
}

// NewVolume makes `musher volume`.
func NewVolume(factory kit.Factory) *cobra.Command {
	noun := &volumeNoun{
		kind:    platform.BlockVolume,
		finds:   kit.Also(kit.FindsDeployment, "list_deployments", "get_volume", "list_volumes", "list_deployment_volumes"),
		creates: kit.Also(kit.FindsDeployment, "list_deployment_replicas", "register_volume", "get_volume"),
		deletes: "delete_volume",
		retries: "retry_volume",
		short:   "Manage the disks of your apps",
		long: `List, get, create, delete and retry volumes.

A volume is a disk that keeps its data when a replica is replaced. One replica has
it at a time. For files that all replicas read and write, use a shared volume.
Most volumes come from an app's components. These commands add one beside them.`,
		createLong: `Add a volume to a deployment that has one part, and wait until a replica has it. An
app with several parts cannot take one this way: use 'musher shared-volume create'.`,
		deleteLong: `Delete a volume and its data, for good. One that a replica has cannot be deleted:
suspend the deployment first.`,
		readyText:      "a replica has it",
		deleteQuestion: "No replica has it now.",
	}

	return noun.command(factory)
}

// NewSharedVolume makes `musher shared-volume`.
func NewSharedVolume(factory kit.Factory) *cobra.Command {
	noun := &volumeNoun{
		kind:    platform.SharedVolume,
		finds:   kit.Also(kit.FindsDeployment, "list_deployments", "get_shared_volume", "list_shared_volumes", "list_deployment_shared_volumes"),
		creates: kit.Also(kit.FindsDeployment, "register_shared_volume", "get_shared_volume"),
		deletes: "delete_shared_volume",
		retries: "retry_shared_volume",
		short:   "Manage the storage that all replicas share",
		long: `List, get, create, delete and retry shared volumes.

A shared volume is a folder that all replicas of an app read and write at the same
time. For a disk of one replica, such as a database's, use a volume.`,
		createLong: `Add a shared volume to a deployment, and wait until replicas can mount it.`,
		deleteLong: `Delete a shared volume and its data, for good. Replicas that have it mounted lose it
at once. Musher does not say whether any do.`,
		readyText:      "replicas can mount it",
		deleteQuestion: "Every replica that has it mounted loses it at once.",
	}

	return noun.command(factory)
}

func (n *volumeNoun) command(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd(string(n.kind), n.short, n.long, n.newListCmd(factory), n.newGetCmd(factory), n.newCreateCmd(factory), n.newDeleteCmd(factory), n.newRetryCmd(factory))
}

// example is a command line of this noun.
func (n *volumeNoun) example(rest string) string { return "  musher " + string(n.kind) + " " + rest }

// addDeploymentFlag adds --deployment to a command that needs none: a name is
// looked up in the whole organization, and more than one match is an error.
func addDeploymentFlag(set *pflag.FlagSet, deployment *string, usage string) {
	set.StringVar(deployment, "deployment", "", usage)
}

const whoseVolume = "Deployment it belongs to, when several have one of this name"

func (n *volumeNoun) newListCmd(factory kit.Factory) *cobra.Command {
	deployment, search := "", ""

	return kit.NewListCmd(factory, &kit.ListSpec[*platform.VolumeInfo]{
		Use:        "list",
		Short:      "List " + n.kind.String() + "s",
		Long:       "List the " + n.kind.String() + "s of the organization, or of one deployment, newest first.",
		Example:    n.example("list") + "\n" + n.example("list --deployment api"),
		Operations: n.finds,
		Flags: func(set *pflag.FlagSet) {
			addDeploymentFlag(set, &deployment, "Only the ones of this deployment")
			set.StringVar(&search, "search", "", "Only the ones whose name contains this")
		},
		Check: func() error {
			if deployment != "" && search != "" {
				return clierrors.UsageFailure("--deployment and --search cannot be used together", "Give one of the two")
			}

			return nil
		},
		Things: n.kind.String() + "s",
		Empty:  "No " + n.kind.String() + "s.",
		Columns: []kit.Column[*platform.VolumeInfo]{
			{Title: "NAME", Value: func(v **platform.VolumeInfo) string { return (*v).Name }},
			{Title: "DEPLOYMENT", Value: func(v **platform.VolumeInfo) string { return (*v).Deployment }},
			{Title: "SIZE", Value: func(v **platform.VolumeInfo) string { return sizeText(*v) }},
			{Title: "USED", Value: func(v **platform.VolumeInfo) string { return usageText((*v).Usage) }},
			{Title: "MOUNTED AT", Value: func(v **platform.VolumeInfo) string { return (*v).MountPath }},
			{Title: "PHASE", Value: func(v **platform.VolumeInfo) string { return (*v).Phase }},
			{Title: "AGE", Value: func(v **platform.VolumeInfo) string { return wording.RelativeAge((*v).CreatedAt, time.Now()) }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[*platform.VolumeInfo], error) {
			return c.ListVolumes(ctx, n.kind, platform.ListVolumesInput{PageInput: page, Deployment: deployment, Search: search})
		},
	})
}

func sizeText(volume *platform.VolumeInfo) string { return strconv.Itoa(volume.SizeGiB) + " GiB" }

func usageText(usage *client.VolumeUsage) string {
	if usage == nil {
		return ""
	}

	return wording.BytesText(float64(usage.UsedBytes))
}

func attachedText(attached *bool) string {
	if attached == nil {
		return "Musher does not say"
	}

	return wording.YesOrNo(*attached)
}

func (n *volumeNoun) newGetCmd(factory kit.Factory) *cobra.Command {
	deployment := ""

	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.VolumeInfo]{
		Use:        "get <name>",
		Short:      "Get a " + n.kind.String() + ", how full it is and why it is not ready",
		Long:       "Get a " + n.kind.String() + " by its name or ID.",
		Example:    n.example("get data"),
		Operations: n.finds,
		Flags:      func(set *pflag.FlagSet) { addDeploymentFlag(set, &deployment, whoseVolume) },
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.VolumeInfo, error) {
			return c.GetVolume(ctx, n.kind, c.Name, deployment)
		},
		Text: func(out *output.Writer, volume *platform.VolumeInfo) {
			kit.WriteFields(out, [][2]string{
				{"Name", volume.Name},
				{"ID", volume.ID},
				{"Deployment", volume.Deployment},
				{"Size", sizeText(volume)},
				{"Used", usageText(volume.Usage)},
				{"Mounted at", volume.MountPath},
				{"Read-only", wording.YesOrNo(volume.IsReadOnly)},
				{"Phase", volume.Phase},
				{"Health", volume.Health},
				{"Attached", attachedText(volume.IsAttached)},
				{"Problem", wording.FirstLine(volume.Problem)},
				{"Created", wording.FormatTimestamp(volume.CreatedAt)},
			})
		},
	})
}

// volumeNarrator tells a person how making a volume goes.
type volumeNarrator struct{ out *output.Writer }

// Making implements platform.VolumeEvents.
func (n volumeNarrator) Making(volume *platform.VolumeInfo) {
	n.out.Info("Preparing %s for %s (%s)", volume.Name, volume.Deployment, sizeText(volume))
	n.out.Muted("  Ctrl-C stops the wait, not the work")
}

// VolumeChanged implements platform.VolumeEvents.
func (n volumeNarrator) VolumeChanged(when time.Time, volume *platform.VolumeInfo) {
	message := volume.Phase
	if volume.Problem != "" {
		message += ": " + wording.FirstLine(volume.Problem)
	}

	n.out.Muted("%s %s", when.UTC().Format(wording.StampLayout), message)
}

const billedStorage = `

Storage is billed by its size for as long as it exists, used or not.`

func (n *volumeNoun) newCreateCmd(factory kit.Factory) *cobra.Command {
	input := client.CreateVolumeInput{}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VolumeInfo]{
		Use:          "create <name>",
		Short:        "Add a " + n.kind.String() + " to a deployment",
		Long:         n.createLong + billedStorage + kit.WaitsHelp,
		Example:      n.example("create data --deployment api --size 10 --mount-path /data"),
		Operations:   n.creates,
		OfDeployment: true,
		OnDeployment: true,
		Rolls:        true,
		Flags: func(set *pflag.FlagSet) {
			set.IntVar(&input.SizeGiB, "size", 0, "Size in GiB (required)")
			set.StringVar(&input.MountPath, "mount-path", "", "Where the app finds it, such as /data (required)")

			if n.kind == platform.BlockVolume {
				set.BoolVar(&input.IsReadOnly, "read-only", false, "The app can only read it")
			}
		},
		Check: func() error {
			switch {
			case input.SizeGiB < 1 || input.SizeGiB > largestVolume:
				return clierrors.UsageFailure("--size must be from 1 to "+strconv.Itoa(largestVolume), "Give the size in GiB, such as --size 10")
			case !volumeMount.MatchString(input.MountPath):
				return clierrors.UsageFailure("--mount-path must be an absolute path", "Give where the app finds it, such as --mount-path /data")
			default:
				return nil
			}
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.VolumeInfo, error) {
			if !volumeName.MatchString(c.Name) {
				return nil, clierrors.UsageFailure(c.Name+" cannot be the name of a "+n.kind.String(),
					"Use 2 to 63 lower-case letters, digits and hyphens, and no hyphen at the start or end")
			}

			input.Name = c.Name

			return c.CreateVolume(ctx, n.kind, c.Target, input, c.Wait, volumeNarrator{c.Out})
		},
		Text: n.made("Created"),
	})
}

// made says what became of a volume, and how to go on when it is not ready.
func (n *volumeNoun) made(done string) func(*output.Writer, *platform.VolumeInfo) {
	return func(out *output.Writer, volume *platform.VolumeInfo) {
		if volume.IsReady() {
			out.Success("%s the %s %s of %s, and %s at %s", done, n.kind, volume.Name, volume.Deployment, n.readyText, volume.MountPath)

			return
		}

		out.Success("Accepted, and not finished yet: the %s %s of %s", n.kind, volume.Name, volume.Deployment)

		if volume.Problem != "" {
			out.Muted("  %s", wording.FirstLine(volume.Problem))
		}

		out.Info("See how it does with 'musher %s get %s --deployment %s'", string(n.kind), volume.Name, volume.Deployment)
	}
}

func (n *volumeNoun) newDeleteCmd(factory kit.Factory) *cobra.Command {
	var (
		deployment string
		found      *platform.VolumeInfo
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VolumeInfo]{
		Use:        "delete <name>",
		Short:      "Delete a " + n.kind.String() + " and its data",
		Long:       n.deleteLong + "\n\nYou are asked to type its name. It is no longer billed after that.",
		Example:    n.example("delete data --deployment api"),
		Operations: kit.Also(n.finds, n.deletes),
		Flags:      func(set *pflag.FlagSet) { addDeploymentFlag(set, &deployment, whoseVolume) },
		Confirm: func(ctx context.Context, c *kit.Call) (kit.Confirmation, error) {
			var err error
			if found, err = c.VolumeToDelete(ctx, n.kind, c.Name, deployment); err != nil {
				return kit.Confirmation{}, err //nolint:wrapcheck // the use case says what failed
			}

			holds := ""
			if used := usageText(found.Usage); used != "" {
				holds = ", " + used + " used"
			}

			return kit.Confirmation{
				Question: "Delete the " + n.kind.String() + " " + found.Name + " of " + found.Deployment + " (" + sizeText(found) + holds +
					", mounted at " + found.MountPath + ")? Its data is lost for good. " + n.deleteQuestion,
				TypeName: found.Name,
			}, nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.VolumeInfo, error) {
			return c.DeleteVolume(ctx, found)
		},
		Text: func(out *output.Writer, volume *platform.VolumeInfo) {
			out.Success("Deleted the %s %s of %s", n.kind, volume.Name, volume.Deployment)
		},
	})
}

func (n *volumeNoun) newRetryCmd(factory kit.Factory) *cobra.Command {
	deployment := ""

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.VolumeInfo]{
		Use:        "retry <name>",
		Short:      "Try a failed " + n.kind.String() + " again",
		Long:       "Try to make or attach a " + n.kind.String() + " again after it failed. Its data stays." + kit.WaitsHelp,
		Example:    n.example("retry data --deployment api"),
		Operations: kit.Also(n.finds, n.retries),
		Rolls:      true,
		Flags:      func(set *pflag.FlagSet) { addDeploymentFlag(set, &deployment, whoseVolume) },
		Run: func(ctx context.Context, c *kit.Call) (*platform.VolumeInfo, error) {
			return c.RetryVolume(ctx, n.kind, c.Name, strings.TrimSpace(deployment), c.Wait, volumeNarrator{c.Out})
		},
		Text: n.made("Repaired"),
	})
}
