package kit

import (
	"io"
	"maps"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// ParamFlags give the values of a blueprint's parameters: --param on the command
// line, and --param-file from a file, which is where a secret comes from.
type ParamFlags struct {
	Params     []string
	ParamFiles []string

	// What Check read from them: texts, and the paths of files.
	Given map[string]string
	Files map[string]string
}

// Register adds --param and --param-file.
func (f *ParamFlags) Register(set *pflag.FlagSet) {
	set.StringArrayVar(&f.Params, "param", nil, "A value to set, as NAME=VALUE; repeat for more")
	set.StringArrayVar(&f.ParamFiles, "param-file", nil, "A value to read from a file, as NAME=PATH; repeat for more")
}

// Check reads the flags, and refuses a value that is given twice.
func (f *ParamFlags) Check() error {
	var err error

	if f.Given, err = parseParams(f.Params); err != nil {
		return err
	}

	if f.Files, err = parseParamFiles(f.ParamFiles); err != nil {
		return err
	}

	for name := range f.Files {
		if _, twice := f.Given[name]; twice {
			return clierrors.UsageFailure(name+" is given twice", "Give each value once")
		}
	}

	return nil
}

// Texts reads the values as they were written. A secret on the command line would
// stay in the shell's history, so it is refused.
func (f *ParamFlags) Texts(form *client.DeployForm) (map[string]string, error) {
	texts := maps.Clone(f.Given)

	for name := range f.Given {
		if field := platform.FormField(form, name); field != nil && field.Sensitive {
			return nil, clierrors.UsageFailure(name+" is a secret, and --param would leave it in your shell's history",
				"Give it with --param-file "+name+"=PATH, or with - as the path to read standard input")
		}
	}

	for name, path := range f.Files {
		text, err := ReadValue(path)
		if err != nil {
			return nil, err
		}

		texts[name] = text
	}

	return texts, nil
}

// parseParams reads --param NAME=VALUE. An error names no value: it can be a
// secret.
func parseParams(pairs []string) (map[string]string, error) {
	given := make(map[string]string, len(pairs))

	for _, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if name = strings.TrimSpace(name); !found || name == "" {
			return nil, clierrors.UsageFailure("Invalid --param value: it does not start with NAME=", "Use --param NAME=VALUE")
		}

		given[name] = value
	}

	return given, nil
}

// parseParamFiles reads --param-file NAME=PATH.
func parseParamFiles(pairs []string) (map[string]string, error) {
	files := make(map[string]string, len(pairs))
	stdin := 0

	for _, pair := range pairs {
		name, path, found := strings.Cut(pair, "=")
		if name = strings.TrimSpace(name); !found || name == "" || path == "" {
			return nil, clierrors.UsageFailure("Invalid --param-file value "+strconv.Quote(pair), "Use --param-file NAME=PATH")
		}

		if path == "-" {
			stdin++
		}

		files[name] = path
	}

	if stdin > 1 {
		return nil, clierrors.UsageFailure("Only one value can come from standard input", "Read the others from a file")
	}

	return files, nil
}

// AskerFor asks a person for the values that an app needs, or is nil when nobody can
// answer.
func AskerFor(out *output.Writer) platform.ParameterAsker {
	prompter := prompt.New(out)
	if out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	return func(field *client.DeployField) (string, error) { return askFor(field, prompter) }
}

// askFor asks for one value. No answer is an empty one.
func askFor(field *client.DeployField, prompter ValuePrompter) (string, error) {
	label := wording.MessageOr(field.Label, field.Name)
	if field.Description != "" {
		label += " (" + field.Description + ")"
	}

	ask := func() (string, error) { return prompter.Input(label, "") }
	if field.Sensitive {
		ask = func() (string, error) { return prompter.Password(label) }
	}

	text, err := ask()
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitGeneral, "Could not read "+field.Name, err)
	}

	return text, nil
}

// ReadValue reads a value from a file, or from standard input for -, without the
// line end that an editor or echo adds.
func ReadValue(path string) (string, error) {
	var (
		data []byte
		err  error
	)

	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = safeio.ReadFile(path)
	}

	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitUsage, "Could not read the value from "+path, err)
	}

	return strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r"), nil
}

// RunningParts are the parts of an app that run on Musher.
func RunningParts(cost *client.ListingCost) []string {
	var parts []string

	for index := range cost.Nodes {
		if !cost.Nodes[index].External {
			parts = append(parts, cost.Nodes[index].Node)
		}
	}

	return parts
}

// PriceText is what an app costs to run.
func PriceText(cost *client.ListingCost) string {
	price := "about " + cost.EstimatedMonthlyRate + " " + strings.ToUpper(cost.Currency) + " a month for compute (" +
		cost.HourlyRate + " an hour) for each replica"

	switch {
	case !cost.Complete:
		price = "at least " + strings.TrimPrefix(price, "about ") + "; part of it has no price yet"
	case cost.RateStatus == client.RatePlaceholder:
		price += "; the price may change"
	}

	return price
}
