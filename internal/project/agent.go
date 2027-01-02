package project

import (
	"maps"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/document"
)

// Agent is what an agent document says of the agent. A text the document leaves out is
// "".
type Agent struct {
	// Document is what all of this was read from.
	Document *document.Document

	Slug        string
	DisplayName string
	// Expertise is the agent's field of work, and Title its role as its own document
	// states it, which agent v2 deprecates.
	Expertise   string
	Title       string
	Description string
	Locale      string
	Timezone    string
	Charter     string
	Placement   AgentPlacement
	// Channels and Surfaces are in the order the document has them.
	Channels []AgentChannel
	Surfaces []AgentSurface
	// Harness is the product name of the harness the agent asks to run on.
	Harness string
	Model   AgentModel
	// Fields are the fields the document states, as spec.profile.title. A name its
	// author chose, such as a channel's, is written *, and what is in a list is not told
	// apart.
	Fields []string
}

// AgentPlacement is where the agent sits in its organization.
type AgentPlacement struct {
	Function, ReportsTo, Home, FrontDoor string
}

// AgentChannel is a place the agent is reached on or posts to.
type AgentChannel struct {
	Name, Type, Direction string
}

// AgentSurface is something the agent works on that people can watch.
type AgentSurface struct {
	Name, Type string
}

// AgentModel is the model an agent was written for. It is advice.
type AgentModel struct {
	Protocol string
	// Preferred are the models' names at their provider, best first.
	Preferred []string
}

// LoadAgent validates an agent document as [Validate] does a file, and says who
// the agent is, both from one reading. The agent is nil when the document is
// wrong. The error is a [PathError] when the file is another kind of document.
func LoadAgent(name string) (*Agent, *Report, error) {
	report := newReport()

	source, err := report.addFile(name)
	if err != nil {
		return nil, nil, err
	}

	return report.agentOf(name, source)
}

// ParseAgent is [LoadAgent] for the text of an agent's document that is no file here, so
// nothing around it is checked. name is what it is called in what is wrong with it.
func ParseAgent(name, text string) (*Agent, *Report, error) {
	report := newReport()
	source, refused := document.Parse(name, []byte(text))

	err := report.addDocument(&item{}, &itemFile{path: name, source: source, refused: refused})
	if err != nil {
		return nil, nil, err
	}

	if len(report.Skipped) > 0 {
		return nil, nil, &PathError{Path: name, Reason: "is not a document that can be checked: " + report.Skipped[0].Reason}
	}

	return report.agentOf(name, source)
}

// agentOf is the agent that a document which was added is about.
func (r *Report) agentOf(name string, source *document.Document) (*Agent, *Report, error) {
	r.conclude()

	if r.Status == StatusInvalid {
		return nil, r, nil
	}

	if r.Documents[0].Kind != "AGENT" {
		return nil, nil, &PathError{Path: name, Reason: "is not an agent document: its kind is " + r.Documents[0].Kind}
	}

	agent := agentIn(rootOf(source))
	agent.Document = source

	return agent, r, nil
}

// agentIn reads a valid agent document.
func agentIn(stated place) *Agent {
	spec := stated.at("spec")
	profile, placement, parts := spec.at("profile"), spec.at("placement"), spec.at("parts")

	agent := &Agent{
		Slug:        stated.at("metadata", "slug").text(),
		DisplayName: profile.at("displayName").text(),
		Expertise:   profile.at("expertise").text(),
		Title:       profile.at("title").text(),
		Description: profile.at("description").text(),
		Locale:      profile.at("locale").text(),
		Timezone:    profile.at("timezone").text(),
		Charter:     spec.at("charter").text(),
		Placement: AgentPlacement{
			Function: placement.at("function").text(), ReportsTo: placement.at("reportsTo").text(),
			Home: placement.at("home").text(), FrontDoor: placement.at("frontDoor").text(),
		},
		Harness: parts.at("harness", "name").text(),
		Model:   AgentModel{Protocol: parts.at("model", "protocol").text()},
		Fields:  fieldsIn(stated),
	}

	for _, channel := range spec.at("channels").members() {
		agent.Channels = append(agent.Channels, AgentChannel{
			Name: channel.name, Type: channel.at("type").text(), Direction: channel.at("direction").text(),
		})
	}

	for _, surface := range spec.at("surfaces").members() {
		agent.Surfaces = append(agent.Surfaces, AgentSurface{Name: surface.name, Type: surface.at("type").text()})
	}

	preferred := parts.at("model", "preferred")
	for index := range preferred.list() {
		agent.Model.Preferred = append(agent.Model.Preferred, preferred.item(index).text())
	}

	return agent
}

// namedByAuthor are the fields whose members the author names.
var namedByAuthor = []string{"spec.accounts", "spec.channels", "spec.credentials", "spec.surfaces"}

// fieldsIn lists what a document states, each field once.
func fieldsIn(root place) []string {
	seen := map[string]bool{}

	var walk func(at place, path string)

	walk = func(at place, path string) {
		members := at.members()
		if len(members) == 0 {
			seen[path] = true

			return
		}

		for _, member := range members {
			name := member.name
			if slices.Contains(namedByAuthor, path) {
				name = "*"
			}

			walk(member.place, strings.TrimPrefix(path+"."+name, "."))
		}
	}

	walk(root, "")

	return slices.Sorted(maps.Keys(seen))
}

// agent decides whether the parts of an agent document that name each other do
// (agent v2 §4.2, §5 and §6).
func (c *check) agent() {
	spec := rootOf(c.source).at("spec")
	accounts, credentials, channels := spec.at("accounts"), spec.at("credentials"), spec.at("channels")

	for _, owners := range []place{credentials, channels} {
		for _, owner := range owners.members() {
			if account := owner.at("account"); account.present && !accounts.at(account.text()).present {
				c.report(RuleAgentAccount, "ERR_UNKNOWN_ACCOUNT", account.pointer, "the agent declares no account of this name")
			}
		}
	}

	access := spec.at("access")
	for i := range access.list() {
		if via := access.item(i).at("via"); via.present && !credentials.at(via.text()).present {
			c.report(RuleAgentAccess, "ERR_UNKNOWN_CREDENTIAL", via.pointer, "the agent declares no credential of this name")
		}
	}

	home, frontDoor := spec.at("placement", "home"), spec.at("placement", "frontDoor")

	for _, field := range []place{home, frontDoor} {
		if field.present && !channels.at(field.text()).present {
			c.report(RuleAgentChannel, "ERR_UNKNOWN_CHANNEL", field.pointer, "the agent declares no channel of this name")
		}
	}

	if channels.at(frontDoor.text(), "direction").is("OUTBOUND") {
		c.report(RuleAgentFrontDoor, "ERR_CHANNEL_NOT_INBOUND", frontDoor.pointer, "must name a channel the agent reads, and this one is OUTBOUND")
	}
}

// IsAgentOf reports whether a document is the one of the agent with a slug: its metadata.slug
// says so, also when the rest of it is wrong. One that cannot be read at all is when it has
// both words, since what it meant to say is not known. A script that starts the agent is none.
func IsAgentOf(slug, text string) bool {
	read, _ := document.Parse(AgentFile, []byte(text))
	if read == nil {
		return strings.Contains(text, "metadata") && strings.Contains(text, slug)
	}

	members, isObject := read.Value().(map[string]any)
	metadata, hasMetadata := members["metadata"].(map[string]any)

	return isObject && hasMetadata && metadata["slug"] == slug
}
