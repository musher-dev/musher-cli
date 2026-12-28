package workflow

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/document"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
)

// buildInputPrefix names the inputs that build secrets become. It differs from
// envInputPrefix, so the two never share a name.
const buildInputPrefix = "build"

// ConvertedProject is a musher.yaml as the files of a project.
type ConvertedProject struct {
	// Files are in the order to write them in.
	Files []project.File
	// Lost says what the documents cannot hold, one line for each thing the
	// file set. All of it is the deployment's, or this machine's.
	Lost []string
}

// ConvertApp writes a musher.yaml as a project. Deploying the project
// publishes the component and the blueprint that deploying the file did, under
// the same slugs, so an app that is deployed already is updated in place.
//
// It touches no files. A document it could not write so that it reads back as
// intended is an error.
func ConvertApp(app *deployspec.App) (*ConvertedProject, error) {
	documents, err := convertApp(app)
	if err != nil {
		return nil, err
	}

	files, err := documents.files()
	if err != nil {
		return nil, err
	}

	return &ConvertedProject{Files: files, Lost: lostFrom(app)}, nil
}

func convertApp(app *deployspec.App) (*projectDocuments, error) {
	input := inputOfApp(app)

	var recipe *build.Recipe
	if app.Spec.Workload.Build != nil {
		recipe = new(recipeOfApp(app.Spec.Workload.Build))
	}

	documents, err := newProjectDocuments(input, recipe)
	if err != nil {
		return nil, err
	}

	for _, key := range secretEnv(app) {
		documents.askFor(envInputName(key), key)
	}

	return documents, nil
}

// supplyByParameter binds a node's input to a parameter of the same name.
func supplyByParameter(blueprint map[string]any, slug, name, label string) {
	ensureObject(object(blueprint, fieldSpec, fieldNodes, slug), fieldBindings)[name] = map[string]any{fieldParameter: name}
	ensureObject(object(blueprint, fieldSpec), fieldParameters)[name] = map[string]any{"ui": map[string]any{"label": label}}
}

// inputOfApp is what deploying a musher.yaml asked for. Its environment and
// its replica count are not here: no document holds them.
func inputOfApp(app *deployspec.App) *DeployInput {
	workload := &app.Spec.Workload
	input := &DeployInput{
		Name: app.Metadata.Name, Image: workload.Image, Kind: workload.Kind, Size: app.Spec.Size,
		Command: workload.Command, Env: workload.Env,
		Endpoints: make(map[string]DeployEndpoint, len(workload.Endpoints)),
	}

	if workload.Schedule != nil {
		input.Schedule = workload.Schedule.Cron
	}

	for name, endpoint := range workload.Endpoints {
		input.Endpoints[name] = DeployEndpoint{
			TargetPort: endpoint.Port(),
			Protocol:   endpoint.Protocol,
			Visibility: endpoint.Visibility,
		}
	}

	return input
}

// recipeOfApp maps a musher.yaml build block onto the engine's recipe.
func recipeOfApp(app *deployspec.AppBuild) build.Recipe {
	recipe := build.Recipe{
		Repository: strings.TrimSpace(app.Repository),
		Context:    strings.TrimSpace(app.Context),
		Dockerfile: strings.TrimSpace(app.Dockerfile),
		Arguments:  maps.Clone(app.Arguments),
	}

	if app.Buildpacks != nil {
		recipe.Buildpacks = &build.Buildpacks{BuilderImage: strings.TrimSpace(app.Buildpacks.BuilderImage)}
	}

	if len(app.Secrets) > 0 {
		recipe.Secrets = make(map[string]build.SecretSource, len(app.Secrets))
		for id, src := range app.Secrets {
			recipe.Secrets[id] = build.SecretSource{Env: src.Env, File: src.File}
		}
	}

	return recipe
}

// projectDocuments are the documents of a project with one component, named
// after the project.
type projectDocuments struct {
	slug                 string
	blueprint, component map[string]any
	// repository is where the config says the component's image goes, or "".
	repository string
}

// askFor takes an input's value out of the documents: the input becomes
// sensitive, and a parameter of the blueprint supplies it.
func (d *projectDocuments) askFor(name, label string) {
	object(d.component, fieldSpec, fieldContract, fieldInputs, name)["sensitive"] = true
	supplyByParameter(d.blueprint, d.slug, name, label)
}

// newProjectDocuments writes a deploy's intent as a project's documents. With a
// recipe the component is built, and otherwise it runs the input's image.
func newProjectDocuments(input *DeployInput, recipe *build.Recipe) (*projectDocuments, error) {
	plan, err := compile(input)
	if err != nil {
		return nil, &UsageError{Err: err}
	}

	component, err := generic(plan.component(1))
	if err != nil {
		return nil, err
	}

	blueprint, err := generic(plan.blueprint(1, "./"+componentPath(plan.slug), 0, input.Size))
	if err != nil {
		return nil, err
	}

	delete(object(blueprint, fieldSpec, fieldNodes, plan.slug), fieldRevision)

	documents := &projectDocuments{slug: plan.slug, blueprint: blueprint, component: component}
	if recipe == nil {
		return documents, nil
	}

	documents.repository = strings.TrimSpace(recipe.Repository)

	return documents, convertBuild(recipe, component, blueprint, plan.slug)
}

// componentPath is where a component document goes, inside .musher/.
func componentPath(stem string) string { return "components/" + stem + ".yaml" }

// configDocument is a project's config. It names a repository for a component
// when there is one.
func configDocument(slug, stem, repository string) map[string]any {
	spec := map[string]any{}
	if repository != "" {
		spec["images"] = map[string]any{stem: repository}
	}

	return map[string]any{
		"specVersion": "v2", "kind": "PROJECT", fieldMetadata: map[string]any{"slug": slug}, fieldSpec: spec,
	}
}

// files are the documents in the order to write them in. The config is the
// last, because it is what makes the others a project.
func (d *projectDocuments) files() ([]project.File, error) {
	blueprint, err := projectFile(project.BlueprintFile, document.Blueprint, d.blueprint)
	if err != nil {
		return nil, err
	}

	component, err := projectFile(componentPath(d.slug), document.Component, d.component)
	if err != nil {
		return nil, err
	}

	config, err := projectFile(project.ConfigFile, document.Project, configDocument(d.slug, d.slug, d.repository))
	if err != nil {
		return nil, err
	}

	return []project.File{blueprint, component, config}, nil
}

// projectFile encodes a document for a path inside .musher/.
func projectFile(name string, family document.Family, value map[string]any) (project.File, error) {
	path := project.Directory + "/" + name

	content, err := encodeDocument(path, family, value)
	if err != nil {
		return project.File{}, err
	}

	return project.File{Path: path, Content: content}, nil
}

// generic is a typed document as JSON values.
func generic(typed any) (map[string]any, error) {
	raw, err := json.Marshal(typed)
	if err != nil {
		return nil, repoerrors.Errorf("write the project: %w", err)
	}

	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, repoerrors.Errorf("write the project: %w", err)
	}

	return value, nil
}

// convertBuild puts the recipe in the component in place of an image. A build
// secret becomes a sensitive input that only the build reads, bound to a
// parameter: a deploy that builds here drops all three.
func convertBuild(recipe *build.Recipe, component, blueprint map[string]any, slug string) error {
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
		supplyByParameter(blueprint, slug, name, id)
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
		lost = append(lost, "spec.replicas: pass --replicas "+strconv.Itoa(app.Spec.Replicas)+" to musher deploy")
	}

	for _, key := range secretEnv(app) {
		lost = append(lost, "spec.workload.env."+key+": it looks like a secret, so its value was left out. "+
			"Give it to the first deploy: musher deploy --env "+key+"=VALUE")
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

// schemaLine tells an editor which schema a document has.
func schemaLine(family document.Family) string {
	name := string(family)

	return "# yaml-language-server: $schema=https://specifications.musher.dev/" + name + "/v2/" + name + ".schema.json\n"
}

// encodeDocument writes a document as YAML, and proves that it reads back as
// the same values and passes its family's schema.
func encodeDocument(path string, family document.Family, value map[string]any) ([]byte, error) {
	node, err := yamlNode(value)
	if err != nil {
		return nil, err
	}

	var buffer bytes.Buffer

	buffer.WriteString(schemaLine(family))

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
			"the values given do not make a valid %s: %s [%s]", path, refused[0].Message, refused[0].Pointer)}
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
