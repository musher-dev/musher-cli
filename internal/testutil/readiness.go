package testutil

import (
	"encoding/json"
	"slices"
)

// ReadinessRequired is the code of the platform's refusal that
// [UnreadyExposure] models.
const ReadinessRequired = "ERR_READINESS_REQUIRED"

// UnreadyExposure is a rule of the platform for its fakes to enforce. It
// refuses to publish a blueprint that makes an HTTP, HTTPS, WS or GRPC endpoint
// public when the component behind it has no readiness probe (COMP-EP-003). The
// result is the pointer to the first such exposure, or "".
//
// The documents are whatever a client sends. component finds the one that a
// node refers to.
func UnreadyExposure(blueprint any, component func(ref string, revision int) any) string {
	var parsed struct {
		Spec struct {
			Nodes map[string]struct {
				ComponentRef string         `json:"componentRef"`
				Revision     int            `json:"revision"`
				Exposure     map[string]any `json:"exposure"`
			} `json:"nodes"`
		} `json:"spec"`
	}

	reread(blueprint, &parsed)

	for name, node := range parsed.Spec.Nodes {
		var target struct {
			Spec struct {
				Workload struct {
					Endpoints map[string]struct {
						Protocol string `json:"protocol"`
					} `json:"endpoints"`
					Health struct {
						Readiness map[string]any `json:"readiness"`
					} `json:"health"`
				} `json:"workload"`
			} `json:"spec"`
		}

		reread(component(node.ComponentRef, node.Revision), &target)

		if target.Spec.Workload.Health.Readiness != nil {
			continue
		}

		for endpoint, exposure := range node.Exposure {
			if detailed, ok := exposure.(map[string]any); ok {
				exposure = detailed["visibility"]
			}

			protocol := target.Spec.Workload.Endpoints[endpoint].Protocol
			if exposure == "PUBLIC" && slices.Contains([]string{"HTTP", "HTTPS", "WS", "GRPC"}, protocol) {
				return "/spec/nodes/" + name + "/exposure/" + endpoint
			}
		}
	}

	return ""
}

// reread decodes a document into the part that a rule reads. A document that
// does not decode leaves it empty: other rules are for those.
func reread(document, into any) {
	if raw, err := json.Marshal(document); err == nil {
		_ = json.Unmarshal(raw, into) //nolint:errcheck // see above
	}
}
