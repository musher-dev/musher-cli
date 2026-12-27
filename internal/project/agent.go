package project

// Agent is who an agent document says the agent is.
type Agent struct {
	Slug        string
	DisplayName string
	// Title is "" for an agent with no job title.
	Title string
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

	report.conclude()

	if report.Status == StatusInvalid {
		return nil, report, nil
	}

	if report.Documents[0].Kind != "AGENT" {
		return nil, nil, &PathError{Path: name, Reason: "is not an agent document: its kind is " + report.Documents[0].Kind}
	}

	stated := rootOf(source)
	profile := stated.at("spec", "profile")

	return &Agent{
		Slug:        stated.at("metadata", "slug").text(),
		DisplayName: profile.at("displayName").text(),
		Title:       profile.at("title").text(),
	}, report, nil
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
