// Package briefing builds what an agent is told when it is started: who it is and where
// it stands, as data (agent v2 §10.1) and as the text a harness is given.
//
// It is pure. It is given what is known and leaves out the rest, and it touches no file,
// network or program.
package briefing

import (
	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/project"
)

// Briefing is what a host hands a harness when it starts an agent. Its shape is the
// specification's interfaces/agent-briefing.schema.json. It holds no credential and no
// grant, and it permits nothing.
type Briefing struct {
	Agent      Agent              `json:"agent"`
	Assignment *Assignment        `json:"assignment,omitempty"`
	Computer   *computer.Computer `json:"computer,omitempty"`
	Engine     *Engine            `json:"engine,omitempty"`
}

// Agent is the part that is the agent's own, from its document.
type Agent struct {
	Slug      string     `json:"slug"`
	Profile   Profile    `json:"profile"`
	Charter   string     `json:"charter,omitempty"`
	Placement *Placement `json:"placement,omitempty"`
	Channels  []Channel  `json:"channels"`
	Surfaces  []Surface  `json:"surfaces"`
}

// Profile says who the agent is.
type Profile struct {
	DisplayName string `json:"displayName"`
	Expertise   string `json:"expertise,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Locale      string `json:"locale,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
}

// Placement is where the agent sits in its organization, as its document says.
type Placement struct {
	Function  string `json:"function,omitempty"`
	ReportsTo string `json:"reportsTo,omitempty"`
	Home      string `json:"home,omitempty"`
	FrontDoor string `json:"frontDoor,omitempty"`
}

// Channel is a channel by name, with its service and direction.
type Channel struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Direction string `json:"direction"`
}

// Surface is a surface by name, with its type.
type Surface struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Assignment is where the agent stands in its organization now. The specification also
// has its organization, its sponsor and whom it acts as, which only Musher knows.
type Assignment struct {
	Desk *Desk `json:"desk,omitempty"`
}

// Desk is the desk the agent staffs.
type Desk struct {
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Purpose  string    `json:"purpose,omitempty"`
	Charter  string    `json:"charter,omitempty"`
	Position *Position `json:"position,omitempty"`
}

// Position is the post the agent fills at its desk.
type Position struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Engine is what drives the agent in this run.
type Engine struct {
	Harness *Product `json:"harness,omitempty"`
	Model   *Product `json:"model,omitempty"`
}

// Product is a harness or a model by its maker's own name for it. A model has no version.
type Product struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// New builds the briefing of an agent. desk is nil when it staffs none, and machine when
// nothing is known of it. The engine is the harness's to fill in, which knows what it is
// started with.
func New(agent *project.Agent, desk *project.Desk, machine *computer.Computer) *Briefing {
	brief := &Briefing{
		Agent: Agent{
			Slug: agent.Slug,
			Profile: Profile{
				DisplayName: agent.DisplayName, Expertise: agent.Expertise, Title: agent.Title,
				Description: agent.Description, Locale: agent.Locale, Timezone: agent.Timezone,
			},
			Charter: agent.Charter,
			// The specification wants both lists, also when they are empty.
			Channels: make([]Channel, 0, len(agent.Channels)),
			Surfaces: make([]Surface, 0, len(agent.Surfaces)),
		},
		Computer: machine,
	}

	if placed := Placement(agent.Placement); placed != (Placement{}) {
		brief.Agent.Placement = &placed
	}

	for _, channel := range agent.Channels {
		brief.Agent.Channels = append(brief.Agent.Channels, Channel(channel))
	}

	for _, surface := range agent.Surfaces {
		brief.Agent.Surfaces = append(brief.Agent.Surfaces, Surface(surface))
	}

	if desk != nil {
		brief.Assignment = &Assignment{Desk: &Desk{
			Slug: desk.Slug, Name: desk.Name, Purpose: desk.Purpose, Charter: desk.Charter,
			Position: (*Position)(desk.Position),
		}}
	}

	return brief
}

// Role is what is said of the agent beside its name, one of the two or neither: the title
// of the position it fills, or else its expertise, or else the title in its own document.
// Expertise is no title, so whoever shows it says what it is (agent v2 §4).
func (b *Briefing) Role() (title, expertise string) {
	desk, profile := b.staffed(), b.Agent.Profile

	switch {
	case desk != nil && desk.Position != nil:
		return desk.Position.Title, ""
	case profile.Expertise != "":
		return "", profile.Expertise
	default:
		return profile.Title, ""
	}
}
