package project

import (
	"path"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// typeString is the value type of a text (component v2 §9).
const typeString = "string"

// The types of component v2 §5.
const (
	typeService  = "SERVICE"
	typeWorker   = "WORKER"
	typeJob      = "JOB"
	typeExternal = "EXTERNAL"
)

const kindComponent = "COMPONENT"

// componentCheck decides the semantic rules of a component document, each of
// which reads only that document (component v2).
type componentCheck struct {
	*check

	kind               string
	workload, contract place
	// read are the inputs something other than the environment reads.
	read map[string]bool
}

func (c *check) component() {
	spec := rootOf(c.source).at("spec")
	decided := &componentCheck{
		check: c, kind: spec.at("type").text(),
		workload: spec.at("workload"), contract: spec.at("contract"), read: map[string]bool{},
	}

	decided.schedule()
	decided.probes()
	decided.endpoints()
	decided.buildSecrets()
	decided.mounts()
	decided.compute()
	decided.inputs()
	decided.outputs()
	decided.providedConnections()
	decided.unusedInputs()
}

func (c *componentCheck) schedule() {
	cron, limit := c.workload.at("schedule", "cron"), c.workload.at("timeLimitSeconds")
	if !cron.present {
		return
	}

	due, valid := readCron(cron.text())
	if !valid {
		c.report(RuleSchedule, "ERR_INVALID_SCHEDULE", cron.pointer,
			"a field of the schedule is not valid; use *, numbers, ranges, steps and commas within the field's range")

		return
	}

	seconds, limited := limit.value.(int64)
	if !limited {
		return
	}

	if period := due.period(); period > 0 && time.Duration(seconds)*time.Second >= period {
		c.report(RuleTimeLimit, "ERR_TIME_LIMIT_NOT_UNDER_SCHEDULE", limit.pointer,
			"must be shorter than the "+period.String()+" between two runs of the schedule")
	}
}

// input decides whether a field names an input that can be read there: a string
// one that always has a value and, for a secret, a sensitive one.
func (c *componentCheck) input(rule Rule, field place, secret bool) {
	name := field.text()
	if name == "" {
		return
	}

	c.read[name] = true

	input := c.contract.at("inputs", name)

	switch {
	case !input.present:
		c.report(rule, codeUnknownInput, field.pointer, "the component declares no input of this name")
	case valueschema.Type(input.at("schema").value) != typeString:
		c.report(rule, codeValueConstraint, field.pointer, "must name an input whose schema is a string's")
	case secret && !sensitive(input):
		c.report(rule, codeValueConstraint, field.pointer, "must name an input that declares sensitive: true")
	case optional(input):
		c.report(rule, codeInputNotGuaranteed, field.pointer,
			"must name an input that always has a value: this one is optional and has no default")
	}
}

func sensitive(declared place) bool {
	return declared.at("sensitive").value == true
}

// optional says whether an input can end up with no value.
func optional(input place) bool {
	return input.at("required").value == false && !input.at("default").present
}

func (c *componentCheck) endpoint(name string) place {
	return c.workload.at("endpoints", name)
}

func (c *componentCheck) probes() {
	for _, probe := range c.workload.at("health").members() {
		c.probedEndpoint(RuleProbeTCP, probe.at("tcp", "endpoint"), "ERR_ENDPOINT_NOT_TCP", "TCP", "HTTP", "WS", "GRPC")
		c.probedEndpoint(RuleProbeGRPC, probe.at("grpc", "endpoint"), "ERR_ENDPOINT_NOT_GRPC", "GRPC")
		c.probedEndpoint(RuleProbeHTTP, probe.at("http", "endpoint"), codeEndpointNotHTTP, "HTTP", "HTTPS")

		for _, header := range probe.at("http", "headers").members() {
			c.input(RuleProbeHeader, header.at("input"), false)
		}

		auth := probe.at("http", "auth")
		c.credential(auth.at("basic", "username"), false)
		c.credential(auth.at("basic", "password"), true)
		c.credential(auth.at("bearer", "token"), true)
	}
}

func (c *componentCheck) probedEndpoint(rule Rule, field place, code document.Code, protocols ...string) {
	if !field.present {
		return
	}

	endpoint := c.endpoint(field.text())

	switch {
	case !endpoint.present:
		c.report(rule, codeUnknownEndpoint, field.pointer, "the component declares no endpoint of this name")
	case !slices.Contains(protocols, endpoint.at("protocol").text()):
		c.report(rule, code, field.pointer, "must name an endpoint whose protocol is "+strings.Join(protocols, " or "))
	}
}

func (c *componentCheck) credential(field place, secret bool) {
	if literal := field.at("value"); secret && literal.present {
		c.report(RuleProbeCredential, codeSensitiveLiteral, literal.pointer,
			"a secret cannot be written in the document; read it from a sensitive input")
	}

	c.input(RuleProbeCredential, field.at("input"), secret)
}

func (c *componentCheck) endpoints() {
	for _, endpoint := range c.workload.at("endpoints").members() {
		tls := endpoint.at("tls")
		c.input(RuleTrustBundle, tls.at("trustBundle", "input"), false)

		if endpoint.at("protocol").is("HTTPS") && !tls.at("verify").is("NONE") && !tls.at("serverName").present {
			c.report(RuleServerName, "WARN_ENDPOINT_SERVER_NAME", endpoint.pointer,
				"should state tls.serverName, which its certificate is checked against")
		}
	}
}

func (c *componentCheck) buildSecrets() {
	build := c.workload.at("build")

	for _, secret := range build.at("secrets").members() {
		c.input(RuleBuildSecret, secret.at("input"), true)

		if build.at("arguments", secret.name).present {
			c.report(RuleBuildSecret, codeConflictingEnvVar, secret.pointer, "is also the name of a build argument")
		}
	}
}

// mounted is a path something is put at in the workload.
type mounted struct{ path, what string }

// mounts decides whether each path is canonical and clear of the others: volumes
// first, then directories, then files, each in the document's order.
func (c *componentCheck) mounts() {
	var taken []mounted

	place := func(rule Rule, field place, what string, rootAllowed bool, clashes func(other mounted) bool) {
		location := field.text()
		if location == "" {
			return
		}

		clash := slices.IndexFunc(taken, clashes)

		switch {
		case !strings.HasPrefix(location, "/") || path.Clean(location) != location:
			c.report(rule, codeInvalidMount, field.pointer, "must be an absolute path with no . or .., no // and no / at its end")
		case location == "/" && !rootAllowed:
			c.report(rule, codeInvalidMount, field.pointer, "must not be /")
		case clash >= 0:
			c.report(rule, codeInvalidMount, field.pointer, "overlaps the path of another "+taken[clash].what)
		}

		taken = append(taken, mounted{path: location, what: what})
	}

	const volume, directory, file = "volume", "directory", "file"

	for _, declared := range c.workload.at("volumes").members() {
		field := declared.at("mountPath")
		place(RuleVolumeMount, field, volume, true, func(other mounted) bool { return overlap(field.text(), other.path) })
	}

	for _, declared := range c.workload.at("directories").members() {
		field := declared.at("path")
		place(RuleDirectoryMount, field, directory, false, func(other mounted) bool { return overlap(field.text(), other.path) })
	}

	for _, declared := range c.workload.at("files").members() {
		c.input(RuleFileInput, declared.at("content", "input"), false)

		field := declared.at("path")
		// A file may sit under a volume, and hides what the volume has there.
		place(RuleFileMount, field, file, false, func(other mounted) bool {
			return under(other.path, field.text()) || other.what != volume && under(field.text(), other.path)
		})
	}
}

// under says whether a path is another or below it.
func under(at, other string) bool {
	return at == other || strings.HasPrefix(at, strings.TrimSuffix(other, "/")+"/")
}

func overlap(one, other string) bool {
	return under(one, other) || under(other, one)
}

func (c *componentCheck) compute() {
	for _, figure := range c.workload.at("compute", "recommended").members() {
		least := c.workload.at("compute", "minimum", figure.name)
		if least.present && number(figure.value) < number(least.value) {
			c.report(RuleRecommendedCompute, "ERR_INVALID_COMPUTE", figure.pointer, "must not be below compute.minimum."+figure.name)
		}
	}
}

func number(value any) float64 {
	switch number := value.(type) {
	case int64:
		return float64(number)
	case float64:
		return number
	default:
		return 0
	}
}

func isConnection(input place) bool {
	return input.at("connection").present
}

func (c *componentCheck) inputs() {
	claimed := map[string]bool{}

	for _, input := range c.contract.at("inputs").sorted() {
		// The protocol of a connection fixes what it holds.
		if isConnection(input.place) {
			continue
		}

		c.valueSchema(input.at("schema"))
		c.literal(input.place, input.at("default"), input.at("default").value)

		variable := input.at("target", "envVar")
		if !variable.present {
			continue
		}

		if claimed[variable.text()] {
			c.report(RuleEnvVarDistinct, codeConflictingEnvVar, variable.pointer, "another input already sets this variable")
		}

		claimed[variable.text()] = true
	}
}

func (c *componentCheck) valueSchema(schema place) {
	problem := valueschema.Check(schema.value)

	switch {
	case problem == nil:
	case problem.Pattern:
		c.report(RuleValuePattern, codeInvalidValueSchema, schema.pointer, "is not a value schema: "+problem.Reason)
	default:
		c.report(RuleValueSchema, codeInvalidValueSchema, schema.pointer, "is not a value schema: "+problem.Reason)
	}
}

// literal decides whether a value written in the document fits what declares it,
// and may be written there at all.
func (c *componentCheck) literal(declared, field place, value any) {
	if !field.present {
		return
	}

	// A schema that is not one is reported itself.
	if schema := declared.at("schema"); valueschema.Check(schema.value) == nil && !valueschema.Fits(schema.value, value) {
		rule := RuleKnownValue
		if valueschema.Type(schema.value) == "array" {
			rule = RuleArrayValue
		}

		c.report(rule, codeValueConstraint, field.pointer, "does not satisfy the schema beside it")
	}

	if sensitive(declared) {
		c.report(RuleKnownValue, codeSensitiveLiteral, field.pointer, "a sensitive value cannot be written in the document")
	}
}

func (c *componentCheck) outputs() {
	for _, output := range c.contract.at("outputs").sorted() {
		from := output.at("from")

		c.valueSchema(output.at("schema"))
		c.literal(output.place, from.at("value"), from.at("value").value)

		switch {
		case from.at("input").present:
			c.forwarded(output.place)
		case from.at("template").present:
			c.composed(output.place)
		case from.at("endpoint").present:
			c.discovered(output.place)
		}
	}
}

// forwarded decides the rules of an output that forwards an input.
func (c *componentCheck) forwarded(output place) {
	field, member := output.at("from", "input"), output.at("from", "member")
	c.read[field.text()] = true

	input := c.contract.at("inputs", field.text())

	switch {
	case !input.present:
		c.report(RuleForwardedInput, codeUnknownInput, field.pointer, "the component declares no input of this name")
	case isConnection(input) && !member.present:
		c.report(RuleForwardedMember, codeUnknownInput, field.pointer, "is a connection, which is read one member at a time; add member")
	case isConnection(input):
		c.forwardedMember(output, input)
	case member.present:
		c.report(RuleForwardedMember, codeUnknownInput, member.pointer, "the input is a value, which has no members")
	case !valueschema.Supplies(input.at("schema").value, output.at("schema").value):
		c.report(RuleForwardedInput, codeValueConstraint, field.pointer, "the type of the input is not the type of the output")
	case optional(input):
		c.report(RuleForwardedPresence, codeInputNotGuaranteed, field.pointer,
			"must name an input that always has a value: this one is optional and has no default")
	}
}

func (c *componentCheck) forwardedMember(output, input place) {
	field := output.at("from", "member")
	member := c.protocols[input.at("connection", "protocol").text()].member(field.text())

	switch {
	case member == nil:
		c.report(RuleForwardedMember, "ERR_UNKNOWN_CONNECTION_MEMBER", field.pointer, "the protocol of the connection has no such member")
	case !valueschema.Supplies(map[string]any{"type": member.Schema.Type}, output.at("schema").value):
		c.report(RuleForwardedMember, codeValueConstraint, output.at("from", "input").pointer,
			"the type of the member is not the type of the output")
	case member.Sensitive && !sensitive(output):
		c.report(RuleForwardedMember, codeValueConstraint, field.pointer, "is a secret, so the output must declare sensitive: true")
	case !member.guaranteed():
		c.report(RuleForwardedPresence, codeInputNotGuaranteed, field.pointer, "a connection of this protocol may not have this member")
	}
}

// composed decides the rules of an output that a template makes.
func (c *componentCheck) composed(output place) {
	field := output.at("from", "template")
	read := readTemplate(field.text(), namespaceSelf)

	if text, constant := read.constant(); constant {
		c.literal(output, field, text)
	}

	c.refuseTemplate(field.pointer, read)

	for _, found := range read.found {
		endpoint, property := endpointRead(found)
		if c.endpointProperty(field.pointer, endpoint, property, true) && property == propertyProxyCIDRs {
			c.report(RuleViewerProperty, codeValueConstraint, field.pointer, "a list cannot be put into a text")
		}
	}

	if schema := output.at("schema"); valueschema.Type(schema.value) != typeString {
		c.report(RuleKnownValue, codeValueConstraint, schema.pointer, "must be a string's, which is what a template produces")
	}
}

// endpointRead is what a ${{ self... }} placeholder reads, or two empty names when
// it does not have the shape endpoints.<endpoint>.<property>.
func endpointRead(found placeholder) (endpoint, property string) {
	const parts = 3
	if len(found.path) != parts || found.path[0] != "endpoints" {
		return "", ""
	}

	return found.path[1], found.path[2]
}

// discovered decides the rules of an output that reads an endpoint's property.
func (c *componentCheck) discovered(output place) {
	from, schema := output.at("from"), output.at("schema")
	property := from.at("property").text()

	c.endpointProperty(from.pointer, from.at("endpoint").text(), property, false)

	declared, produced := valueschema.Type(schema.value), endpointProperties[property].kind

	switch {
	case produced == "":
	case produced == "array":
		if declared != produced || valueschema.Type(schema.at("items").value) != typeString {
			c.report(RuleViewerProperty, codeValueConstraint, schema.pointer, "must be an array of strings, which is what the property is")
		}
	case !valueschema.Supplies(map[string]any{"type": produced}, schema.value):
		c.report(RuleKnownValue, codeValueConstraint, schema.pointer, "must be the type of the property, "+produced)
	}
}

// endpointProperty decides whether an output can read a property of one of the
// component's endpoints, and says whether it can.
func (c *componentCheck) endpointProperty(pointer, name, property string, inTemplate bool) bool {
	endpoint := c.endpoint(name)
	known, defined := endpointProperties[property]

	switch {
	case !endpoint.present:
		rule := RuleEndpointExists

		switch {
		case c.kind == typeExternal:
			rule = RuleExternalEndpoint
		case inTemplate:
			rule = RuleTemplatePath
		}

		c.report(rule, codeUnknownEndpoint, pointer, "names no endpoint that the component declares")
	case !defined:
		c.report(RuleTemplatePath, "ERR_UNKNOWN_ENDPOINT_PROPERTY", pointer, "names a property that endpoints do not have")
	case known.protocols != nil && !slices.Contains(known.protocols, endpoint.at("protocol").text()):
		c.report(known.rule, known.mismatch, pointer, "an endpoint of this protocol does not have this property")
	case known.needs != "" && c.kind == typeWorker:
		rule := RuleWorkerEndpoint
		if known.needs == needsViewer {
			rule = RuleViewerProperty
		}

		c.report(rule, codeEndpointNotExposable, pointer, "a WORKER is never public, so its endpoints do not have this property")
	case known.mode == modeOIDC && !endpoint.at("oidc").present:
		c.report(RuleOIDCProperty, codeEndpointNotOIDC, pointer, "the endpoint declares no oidc")
	default:
		return true
	}

	return false
}

func (c *componentCheck) unusedInputs() {
	if c.kind == typeExternal {
		return
	}

	for _, input := range c.contract.at("inputs").members() {
		if !isConnection(input.place) && !input.at("target").present && !c.read[input.name] {
			c.report(RuleInputUsed, "ERR_UNUSED_INPUT", input.pointer, "has no target, and nothing in the component reads it")
		}
	}
}

func (c *componentCheck) providedConnections() {
	for _, provided := range c.contract.at("providedConnections").members() {
		known := c.protocols[provided.at("connection", "protocol").text()]
		if known == nil {
			continue
		}

		mapped := provided.at("members")

		for _, member := range known.Members {
			if member.Presence == "required" && !mapped.at(member.Name).present {
				c.report(RuleProvidedConnection, codeInvalidProvided, mapped.pointer, "must map "+member.Name+", which the protocol requires")
			}
		}

		for _, field := range mapped.members() {
			if reason := c.cannotCarry(known.member(field.name), field.text()); reason != "" {
				c.report(RuleProvidedConnection, codeInvalidProvided, field.pointer, reason)
			}
		}
	}
}

// cannotCarry is why an output cannot supply a member of a connection, or "".
func (c *componentCheck) cannotCarry(member *protocolMember, name string) string {
	output := c.contract.at("outputs", name)

	switch {
	case member == nil:
		return "the protocol has no such member"
	case member.derived():
		return "is composed from the other members, so nothing supplies it"
	case !output.present:
		return "the component declares no output of this name"
	case valueschema.Type(output.at("schema").value) != member.Schema.Type:
		return "must name an output whose type is " + member.Schema.Type
	case member.Sensitive && !sensitive(output):
		return "is a secret, so it must name an output that declares sensitive: true"
	case member.Role == "locator" && !c.isOwnAddress(output.at("from", "template").text()):
		return "must name an output that is http:// or https://, the private address of one of the component's endpoints " +
			"that speaks it, and an optional path"
	default:
		return ""
	}
}

// isOwnAddress says whether a template is a private URL of one of the component's
// own endpoints and can be nothing else (COMP-CONNECTION-005).
func (c *componentCheck) isOwnAddress(text string) bool {
	scheme, _, found := strings.Cut(text, "://")
	read := readTemplate(text, namespaceSelf)

	if !found || len(read.wrong) > 0 || len(read.found) == 0 || read.found[0].start != len(scheme+"://") {
		return false
	}

	host := read.found[0]
	endpoint, property := endpointRead(host)

	// The two schemes are named as the protocols that speak them.
	protocol := strings.ToUpper(scheme)
	if protocol != "HTTP" && protocol != "HTTPS" || !c.endpoint(endpoint).at("protocol").is(protocol) {
		return false
	}

	end, rest := host.end, read.found[1:]

	switch property {
	case "privateAddress":
	case "privateHostname":
		if len(rest) == 0 || text[end:rest[0].start] != ":" {
			break
		}

		if own, port := endpointRead(rest[0]); own == endpoint && port == "privatePort" {
			end, rest = rest[0].end, rest[1:]
		}
	default:
		return false
	}

	after := text[end:]

	return len(rest) == 0 && (after == "" || strings.HasPrefix(after, "/") && !strings.ContainsAny(after, "?#"))
}
