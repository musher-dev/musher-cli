package workflow

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/document"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
)

// buildInputPrefix names the inputs that build secrets become. It differs from
// envInputPrefix, so the two never share a name.
const buildInputPrefix = "build"

// ProjectFile is one document of a project, to be written.
type ProjectFile struct {
	// Path is where it goes, relative to the directory that will hold
	// .musher/, with forward slashes.
	Path    string
	Content []byte
}

// ConvertedProject is a musher.yaml as the files of a project.
type ConvertedProject struct {
	Files []ProjectFile
	// Lost says what the documents cannot hold, one line for each thing the
	// file set. All of it is the deployment's, or this machine's.
	Lost []string
}

// ConvertApp writes a musher.yaml as a project. Deploying the project
// publishes the component and the blueprint that deploying the file does, under
// the same slugs, so an app that is deployed already is updated in place.
//
// It touches no files. A document it could not write so that it reads back as
// intended is an error.
func ConvertApp(app *deployspec.App) (*ConvertedProject, error) {
	input := &DeployInput{Size: app.Spec.Size}
	input.ApplyApp(app)

	plan, err := compile(input)
	if err != nil {
		return nil, &UsageError{Err: err}
	}

	component, err := generic(plan.component(1))
	if err != nil {
		return nil, err
	}

	blueprint, err := generic(plan.blueprint(1, "./components/"+plan.slug+".yaml", 0, input.Size))
	if err != nil {
		return nil, err
	}

	delete(object(blueprint, fieldSpec, fieldNodes, plan.slug), fieldRevision)

	config := map[string]any{
		"specVersion": "v2",
		"kind":        "PROJECT",
		fieldMetadata: map[string]any{"slug": plan.slug},
		fieldSpec:     map[string]any{},
	}

	if app.Spec.Workload.Build != nil {
		if err := convertBuild(app.Spec.Workload.Build, component, blueprint, plan.slug); err != nil {
			return nil, err
		}

		config[fieldSpec] = map[string]any{
			"images": map[string]any{plan.slug: strings.TrimSpace(app.Spec.Workload.Build.Repository)},
		}
	}

	converted := &ConvertedProject{Lost: lostFrom(app)}

	for _, file := range []struct {
		path   string
		family document.Family
		value  map[string]any
	}{
		{project.ConfigFile, document.Project, config},
		{"blueprint.yaml", document.Blueprint, blueprint},
		{"components/" + plan.slug + ".yaml", document.Component, component},
	} {
		path := project.Directory + "/" + file.path

		content, err := encodeDocument(path, file.family, file.value)
		if err != nil {
			return nil, err
		}

		converted.Files = append(converted.Files, ProjectFile{Path: path, Content: content})
	}

	return converted, nil
}

// generic is a typed document as JSON values.
func generic(typed any) (map[string]any, error) {
	raw, err := json.Marshal(typed)
	if err != nil {
		return nil, repoerrors.Errorf("convert musher.yaml: %w", err)
	}

	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, repoerrors.Errorf("convert musher.yaml: %w", err)
	}

	return value, nil
}

// convertBuild puts the recipe in the component in place of an image. A build
// secret becomes a sensitive input that only the build reads, bound to a
// parameter: a deploy that builds here drops all three.
func convertBuild(app *deployspec.AppBuild, component, blueprint map[string]any, slug string) error {
	recipe := RecipeFromApp(app)
	written := map[string]any{}

	for name, value := range map[string]string{"context": recipe.Context, "dockerfile": recipe.Dockerfile} {
		if value != "" {
			written[name] = value
		}
	}

	if recipe.Buildpacks != nil {
		written["buildpacks"] = map[string]any{"builderImage": recipe.Buildpacks.BuilderImage}
	}

	if len(recipe.Arguments) > 0 {
		arguments := map[string]any{}
		for name, value := range recipe.Arguments {
			arguments[name] = value
		}

		written["arguments"] = arguments
	}

	for _, id := range sortedKeys(recipe.Secrets) {
		name := inputName(buildInputPrefix, id)
		if len(name) > maxInputNameLength || !inputNameRE.MatchString(name) {
			return &UsageError{Err: repoerrors.Errorf("build secret %q cannot be expressed as a platform input; rename it", id)}
		}

		inputs := ensureObject(ensureObject(object(component, fieldSpec), fieldContract), fieldInputs)
		if inputs[name] != nil {
			return &UsageError{Err: repoerrors.Errorf("build secret %q maps to the same platform input as another; rename one of them", id)}
		}

		ensureObject(written, fieldSecrets)[id] = map[string]any{fieldInput: name}
		inputs[name] = map[string]any{
			"description": "Value of the " + id + " build secret.",
			"schema":      map[string]any{"type": "string"},
			"sensitive":   true,
		}
		ensureObject(object(blueprint, fieldSpec, fieldNodes, slug), fieldBindings)[name] = map[string]any{fieldParameter: name}
		ensureObject(object(blueprint, fieldSpec), fieldParameters)[name] = map[string]any{"ui": map[string]any{"label": id}}
	}

	workload := object(component, fieldSpec, fieldWorkload)
	delete(workload, fieldSource)

	workload[fieldBuild] = written

	return nil
}

// lostFrom lists what a project's documents have no place for.
func lostFrom(app *deployspec.App) []string {
	var lost []string

	if app.Spec.Environment != "" {
		lost = append(lost, "spec.environment: pass --environment "+app.Spec.Environment+" to musher deploy")
	}

	if app.Spec.Replicas > 1 {
		lost = append(lost, "spec.replicas: pass --replicas to musher deploy; it applies to a new deployment")
	}

	if app.Spec.Workload.Build == nil {
		return lost
	}

	for _, id := range sortedKeys(app.Spec.Workload.Build.Secrets) {
		if source := app.Spec.Workload.Build.Secrets[id]; source.Env != id {
			lost = append(lost, "spec.workload.build.secrets."+id+": its value is now read from the environment variable "+id)
		}
	}

	return lost
}

// memberOrder is the order a reader expects a document's members in. Any other
// follows, in alphabetical order.
var memberOrder = []string{
	"specVersion", "kind", fieldMetadata, "slug", fieldRevision, "description", "type",
	fieldNodes, fieldComponent, fieldCompute, "exposure", fieldBindings, fieldParameters,
	fieldWorkload, fieldSource, fieldBuild, "context", "dockerfile", "command", "schedule", "endpoints", fieldContract,
	fieldSpec,
}

// encodeDocument writes a document as YAML, and proves that it reads back as
// the same values and passes its family's schema.
func encodeDocument(path string, family document.Family, value map[string]any) ([]byte, error) {
	node, err := yamlNode(value)
	if err != nil {
		return nil, err
	}

	var buffer bytes.Buffer

	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)

	if err = encoder.Encode(node); err != nil {
		return nil, repoerrors.Errorf("write %s: %w", path, err)
	}

	if err = encoder.Close(); err != nil {
		return nil, repoerrors.Errorf("write %s: %w", path, err)
	}

	parsed, refused := document.Parse(path, buffer.Bytes())
	if parsed != nil {
		if refused, err = parsed.ValidateStructure(family); err != nil {
			return nil, repoerrors.Errorf("check %s: %w", path, err)
		}
	}

	if len(refused) > 0 {
		return nil, &UsageError{Err: repoerrors.Errorf(
			"musher.yaml cannot be written as a project: %s: %s [%s]", path, refused[0].Message, refused[0].Pointer)}
	}

	read, err := json.Marshal(parsed.Value())
	if err != nil {
		return nil, repoerrors.Errorf("check %s: %w", path, err)
	}

	var again map[string]any
	if err = json.Unmarshal(read, &again); err != nil || !reflect.DeepEqual(again, value) {
		return nil, repoerrors.Errorf("%s would not read back as it was meant", path)
	}

	return buffer.Bytes(), nil
}

// plainText is a string that every YAML reader takes for a string without
// quotes. Anything else is quoted, so that no value turns into a number, a
// boolean or a null.
var plainText = regexp.MustCompile(`^[A-Za-z./][A-Za-z0-9 ./_:@-]*[A-Za-z0-9./]$`)

// yamlWords are plain words that some YAML reader takes for something else.
var yamlWords = []string{"true", "false", "null", "yes", "no", "on", "off"}

func yamlNode(value any) (*yaml.Node, error) {
	switch value := value.(type) {
	case map[string]any:
		node := &yaml.Node{Kind: yaml.MappingNode}

		names := sortedKeys(value)
		slices.SortStableFunc(names, func(a, b string) int { return memberRank(a) - memberRank(b) })

		for _, name := range names {
			member, err := yamlNode(value[name])
			if err != nil {
				return nil, err
			}

			node.Content = append(node.Content, textNode(name), member)
		}

		return node, nil
	case []any:
		node := &yaml.Node{Kind: yaml.SequenceNode}

		for _, item := range value {
			member, err := yamlNode(item)
			if err != nil {
				return nil, err
			}

			node.Content = append(node.Content, member)
		}

		return node, nil
	case string:
		return textNode(value), nil
	default:
		node := &yaml.Node{}
		if err := node.Encode(value); err != nil {
			return nil, repoerrors.Errorf("write a value as YAML: %w", err)
		}

		return node, nil
	}
}

func memberRank(name string) int {
	if rank := slices.Index(memberOrder, name); rank >= 0 {
		return rank
	}

	return len(memberOrder)
}

func textNode(value string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	if !plainText.MatchString(value) || strings.Contains(value, ": ") || slices.Contains(yamlWords, strings.ToLower(value)) {
		node.Style = yaml.DoubleQuotedStyle
	}

	return node
}
