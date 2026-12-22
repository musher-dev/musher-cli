package project

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// exposure is how a node exposes an endpoint, whichever form the document uses
// (blueprint v2 §4.5). One left out is private.
type exposure struct {
	place

	public bool
	// mode is the viewer identity mode, or "" for none.
	mode   string
	claims []any
}

func exposureOf(declared *node, endpoint string) exposure {
	at := declared.at("exposure", endpoint)

	return exposure{
		place: at, public: at.is("PUBLIC") || at.at("visibility").is("PUBLIC"),
		mode: at.at("viewerIdentity").text(), claims: at.at("viewerClaims").list(),
	}
}

// exposure decides whether the component allows what a node selects for each of
// its endpoints.
func (c *blueprintCheck) exposure(declared *node) {
	for _, selected := range declared.at("exposure").members() {
		endpoint := declared.endpoint(selected.name)
		exposed := exposureOf(declared, selected.name)

		switch {
		case !endpoint.present:
			c.report(RuleExposure, codeUnknownEndpoint, selected.pointer, "the node's component declares no endpoint of this name")
		case exposed.public && declared.kind == typeWorker:
			c.report(RuleExposure, codeEndpointNotExposable, selected.pointer, "a WORKER serves only the platform and other nodes, so its endpoints cannot be PUBLIC")
		default:
			c.selection(declared, &exposed, endpoint)
		}
	}
}

// apiKey decides whether the parameter an exposure takes its API key from is one
// (BP-ACCESS-016).
func (c *blueprintCheck) apiKey(field place) {
	if !field.present {
		return
	}

	parameter := c.parameters.at(field.text())

	switch {
	case !parameter.present:
		c.report(RuleAPIKey, codeUnknownParameter, field.pointer, "the blueprint declares no parameter of this name")

		return
	case !parameter.at("generator").present:
		c.report(RuleAPIKey, "ERR_INVALID_API_KEY_PARAMETER", field.pointer, "must name a parameter that has a generator")
	}

	c.use(field.text()).named = true
}

func (c *blueprintCheck) selection(declared *node, exposed *exposure, endpoint place) {
	protocol := endpoint.at("protocol").text()

	if exposed.public && slices.Contains(urlAddressed, protocol) && !declared.component.at("spec", "workload", "health", "readiness").present {
		c.report(RuleReadiness, "ERR_READINESS_REQUIRED", exposed.pointer,
			"a PUBLIC "+protocol+" endpoint needs a readiness probe, so that no request reaches a replica that is not ready; "+
				"add health.readiness to the component", declared.within(declared.component.at("spec", "workload")))
	}

	if access := exposed.at("access"); access.is("RESTRICTED") && !slices.Contains(httpRouted, protocol) {
		c.report(RuleAccess, codeEndpointNotHTTP, access.pointer, "signing in needs an endpoint whose protocol is "+strings.Join(httpRouted, " or "))
	}

	if exposed.mode == modeOIDC && !endpoint.at("oidc").present {
		c.report(RuleSelection, codeEndpointNotOIDC, exposed.at("viewerIdentity").pointer, "the component's endpoint declares no oidc")
	}

	exemptible := endpoint.at("exemptibleRequests")
	exemptions := exposed.at("accessExemptions")

	for i, exemption := range exemptions.list() {
		if exemption == "PATHS" && !exemptible.at("paths").present ||
			exemption == "BEARER" && exemptible.at("bearerToken").value != true {
			c.report(RuleSelection, "ERR_EXEMPTION_NOT_DECLARED", exemptions.pointer+"/"+strconv.Itoa(i),
				"the component's endpoint does not offer this in exemptibleRequests")
		}
	}
}

// exposedOutputs decides whether the outputs of a node's component read only what
// the node's exposure gives an endpoint.
func (c *blueprintCheck) exposedOutputs(declared *node) {
	for _, output := range declared.component.at("spec", "contract", "outputs").members() {
		for _, read := range endpointReads(output.at("from")) {
			property := endpointProperties[read.property]
			exposed := exposureOf(declared, read.endpoint)

			pointer := exposed.pointer
			if !exposed.present {
				pointer = declared.at("componentRef").pointer
			}

			switch {
			case property.needs == needsPublic && !exposed.public:
				c.report(RuleExposure, "ERR_ENDPOINT_NOT_PUBLIC", pointer,
					"the component's output "+output.name+" reads "+read.property+" of its endpoint "+read.endpoint+", which only a PUBLIC one has",
					declared.within(output.place))
			case property.needs == needsViewer &&
				(exposed.mode != property.mode || property.claim != "" && !slices.Contains(exposed.claims, any(property.claim))):
				c.report(RuleAccess, "ERR_VIEWER_IDENTITY_NOT_FORWARDED", pointer,
					"the component's output "+output.name+" reads "+read.property+" of its endpoint "+read.endpoint+", which needs viewerIdentity: "+
						strings.TrimSuffix(property.mode+" with the claim "+property.claim, " with the claim "),
					declared.within(output.place))
			}
		}
	}
}

type endpointReading struct{ endpoint, property string }

// endpointReads are the endpoint properties an output is made of.
func endpointReads(from place) []endpointReading {
	if name := from.at("endpoint"); name.present {
		return []endpointReading{{name.text(), from.at("property").text()}}
	}

	var found []endpointReading

	for _, placeholder := range readTemplate(from.at("template").text(), namespaceSelf).found {
		endpoint, property := endpointRead(placeholder)
		found = append(found, endpointReading{endpoint, property})
	}

	return found
}

// hostMounts decides whether every endpoint that is served under a path of
// another one can be (BP-HOST-003). It goes by name, so that of two that overlap
// the same one is reported however the document orders them.
func (c *blueprintCheck) hostMounts() {
	taken := map[string][]string{}

	for _, mounting := range slices.SortedFunc(slices.Values(c.nodes), func(a, b *node) int { return strings.Compare(a.name, b.name) }) {
		for _, selected := range mounting.at("exposure").sorted() {
			mount := selected.at("mount")
			if !mount.present {
				continue
			}

			name, endpoint, served := mount.at("node").text(), mount.at("endpoint").text(), mount.at("path").text()
			host := c.node(name)

			switch {
			case host == nil:
				c.report(RuleHostMount, codeUnknownNode, mount.at("node").pointer, "the blueprint has no node of this name")

				continue
			case host.runs && !host.endpoint(endpoint).present:
				c.report(RuleHostMount, codeUnknownEndpoint, mount.at("endpoint").pointer, "the node's component declares no endpoint of this name")

				continue
			}

			if reason := cannotMount(mounting, selected.name, host, endpoint, served); reason != "" {
				c.report(RuleHostMount, codeInvalidHostMount, mount.pointer, reason)

				continue
			}

			key := name + "/" + endpoint
			if slices.ContainsFunc(taken[key], func(other string) bool { return overlap(served, other) }) {
				c.report(RuleHostMount, codeInvalidHostMount, mount.pointer, "its path overlaps that of another mount on the same endpoint")
			}

			taken[key] = append(taken[key], served)
		}
	}
}

// cannotMount is why an endpoint cannot be served under a path of another, or "".
func cannotMount(mounting *node, own string, host *node, endpoint, served string) string {
	exposed := exposureOf(host, endpoint)

	routed := func(declared *node, name string) bool {
		return !declared.runs || slices.Contains(httpRouted, declared.endpoint(name).at("protocol").text())
	}

	switch {
	case host == mounting && endpoint == own:
		return "an endpoint cannot be mounted on itself"
	case !exposed.public:
		return "the endpoint it is mounted on must be PUBLIC"
	case exposed.at("mount").present:
		return "the endpoint it is mounted on is mounted itself"
	case path.Clean(served) != served:
		return "its path must hold no . or .. segment"
	case under(served, "/.musher"):
		return "its path is one the platform serves its sign-in under"
	case !routed(mounting, own), !routed(host, endpoint):
		return "both endpoints must have a protocol that is " + strings.Join(httpRouted, " or ")
	default:
		return ""
	}
}

// startCondition is what another node can wait for a node to be, or "" when a
// rollout does not start it.
func startCondition(declared *node) string {
	switch {
	case declared.kind == typeService, declared.kind == typeWorker:
		return "READY"
	case declared.kind == typeJob && !declared.component.at("spec", "workload", "schedule").present:
		return "SUCCEEDED"
	default:
		return ""
	}
}

// startOrder decides whether the order nodes start in can hold (blueprint v2
// §4.6).
func (c *blueprintCheck) startOrder() {
	waits := map[string][]string{}

	for _, declared := range c.nodes {
		order := declared.at("startAfter")
		if !order.present {
			continue
		}

		if declared.runs && startCondition(declared) == "" {
			c.report(RuleStartOrder, codeInvalidStartOrder, order.pointer, "a rollout does not start this node, so it cannot wait for another")
		}

		for i := range order.list() {
			entry := order.item(i)
			awaited := c.node(entry.at("node").text())

			if awaited == nil {
				c.report(RuleStartOrder, codeUnknownNode, entry.at("node").pointer, "the blueprint has no node of this name")

				continue
			}

			waits[declared.name] = append(waits[declared.name], awaited.name)

			if awaited.runs && !entry.at("condition").is(startCondition(awaited)) {
				c.report(RuleStartOrder, codeInvalidStartOrder, entry.at("condition").pointer,
					"must be READY for a SERVICE or a WORKER, and SUCCEEDED for a JOB with no schedule; nothing else can be waited for")
			}
		}
	}

	names := make([]string, 0, len(c.nodes))
	for _, declared := range c.nodes {
		names = append(names, declared.name)
	}

	if len(ordered(names, waits)) < len(names) {
		c.report(RuleStartCycle, "ERR_START_CYCLE", "/spec/nodes", "the nodes wait for each other in a circle through startAfter")
	}
}

// ordered lists the keys so that each comes after those it depends on. A key on a
// cycle, or after one, is left out.
func ordered[K comparable](keys []K, needs map[K][]K) []K {
	waiting := map[K]int{}
	dependents := map[K][]K{}

	for _, key := range keys {
		waiting[key] = 0
	}

	for _, key := range keys {
		for _, need := range needs[key] {
			if _, known := waiting[need]; known {
				waiting[key]++

				dependents[need] = append(dependents[need], key)
			}
		}
	}

	found := make([]K, 0, len(keys))

	for _, key := range keys {
		if waiting[key] == 0 {
			found = append(found, key)
		}
	}

	for i := 0; i < len(found); i++ {
		for _, dependent := range dependents[found[i]] {
			waiting[dependent]--

			if waiting[dependent] == 0 {
				found = append(found, dependent)
			}
		}
	}

	return found
}
