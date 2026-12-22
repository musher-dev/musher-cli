package project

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
