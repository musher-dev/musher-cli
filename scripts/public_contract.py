#!/usr/bin/env python3
"""Cut platform-api's public OpenAPI file down to what this CLI uses of it.

The whole file is 4.5 MB, too much to keep in git for each release. This keeps
the operations internal/client calls and, of their schemas, what a test can hold
a Go type to: names, types, null, required and enum. A document that a component
or blueprint version carries is left out: the specifications describe it.

To move to another platform-api release:

  git -C <platform-api> show vX.Y.Z:platform-api/contracts/openapi/public.json > public.json
  python3 scripts/public_contract.py public.json X.Y.Z

testdata/desk-work-contract.json is the same for the desk work routes that 52.0.0
removed, cut from 51.0.1 with a third argument, `desk-work`. It goes with
internal/client/work_records.go.
"""

import hashlib
import json
import re
import sys
from pathlib import Path

OUT = Path(__file__).resolve().parent.parent / "internal/client/testdata/public-contract.json"
RECORDS_OUT = OUT.with_name("desk-work-contract.json")
RECORDS_OPERATIONS = [
    "GET /v1/organizations/{}/desks/{}/work",
    "POST /v1/organizations/{}/desks/{}/work",
    "POST /v1/organizations/{}/desks/{}/work/{}:end",
]
LIBRARIES = ("components", "blueprints")
OPERATIONS = [
    "GET /v1/organizations",
    "GET /v1/organizations/{}/members",
    "GET /v1/organizations/{}/roles/{}",
    "GET /v1/organizations/{}/deployments",
    "GET /v1/organizations/{}/deployments:byName",
    "POST /v1/organizations/{}/deployments:deployBlueprint",
    "GET /v1/organizations/{}/deployments/{}/endpoints",
    "GET /v1/organizations/{}/environments",
    "POST /v1/organizations/{}/environments",
    "GET /v1/environments/{}",
    "PATCH /v1/environments/{}",
    "POST /v1/environments/{}:markAsDefault",
    "POST /v1/environments/{}:archive",
    "GET /v1/organizations/{}/variables",
    "POST /v1/organizations/{}/variables",
    "GET /v1/organizations/{}/variables/{}",
    "PATCH /v1/organizations/{}/variables/{}",
    "DELETE /v1/organizations/{}/variables/{}",
    "PUT /v1/organizations/{}/variables/{}/overrides/{}",
    "DELETE /v1/organizations/{}/variables/{}/overrides/{}",
    "GET /v1/deployments/{}/resolution",
    "GET /v1/deployments/{}/custom-domains",
    "POST /v1/deployments/{}/custom-domains",
    "GET /v1/custom-domains/{}",
    "POST /v1/custom-domains/{}:verify",
    "POST /v1/custom-domains/{}:retire",
    "GET /v1/organizations/{}/endpoints/{}",
    "POST /v1/organizations/{}/endpoints/{}:setAccessPolicy",
    "POST /v1/organizations/{}/endpoints/{}:setPreviewCapture",
    "GET /v1/organizations/{}/registry-credentials",
    "POST /v1/organizations/{}/registry-credentials",
    "GET /v1/organizations/{}/registry-credentials/{}",
    "PATCH /v1/organizations/{}/registry-credentials/{}",
    "POST /v1/organizations/{}/registry-credentials/{}:verify",
    "DELETE /v1/organizations/{}/registry-credentials/{}",
    "GET /v1/organizations/{}/agents",
    "POST /v1/organizations/{}/agents",
    "GET /v1/organizations/{}/hosted-agents",
    "POST /v1/organizations/{}/hosted-agents",
    "GET /v1/organizations/{}/hosted-agents/{}",
    "PATCH /v1/organizations/{}/hosted-agents/{}",
    "DELETE /v1/organizations/{}/hosted-agents/{}",
    "POST /v1/organizations/{}/hosted-agents/{}:stop",
    "POST /v1/organizations/{}/hosted-agents/{}:resume",
    "POST /v1/organizations/{}/hosted-agents/{}:restart",
    "GET /v1/organizations/{}/hosted-agents/{}/service-tokens",
    "POST /v1/organizations/{}/hosted-agents/{}/service-tokens",
    "PUT /v1/organizations/{}/hosted-agents/{}/service-tokens/{}",
    "GET /v1/organizations/{}/hosted-agents/{}/usage",
    "GET /v1/organizations/{}/hosted-agents/{}/cost",
    "GET /v1/organizations/{}/hosted-agent-templates",
    "GET /v1/organizations/{}/hosted-agent-models",
    "GET /v1/hosted-agent-templates",
    "GET /v1/organizations/{}/agents/{}/health-report",
    "GET /v1/organizations/{}/desks/staffed-by/{}",
    "PUT /v1/organizations/{}/agents/mine/health-report",
    "PUT /v1/organizations/{}/agents/mine/access-report",
    "PUT /v1/organizations/{}/agents/mine/spec",
    "GET /v1/organizations/{}/agents/{}/spec",
    "POST /v1/organizations/{}/agents/{}/spec:import",
    "GET /v1/organizations/{}/agents/{}/setup",
    "GET /v1/organizations/{}/features",
    "GET /v1/organizations/{}/desks",
    "GET /v1/organizations/{}/desks/{}",
    "POST /v1/organizations/{}/desks",
    "PUT /v1/organizations/{}/desks/{}/details",
    "PUT /v1/organizations/{}/desks/{}/charter",
    "PUT /v1/organizations/{}/desks/{}/channels",
    "POST /v1/organizations/{}/desks/{}/staffings",
    "POST /v1/organizations/{}/desks/{}/staffings/{}:end",
    "GET /v1/organizations/{}/desk-staffings/mine",
    "GET /v1/organizations/{}/desks/{}/document",
    "GET /v1/organizations/{}/desks/{}/worklist",
    "POST /v1/organizations/{}/desks/{}/worklist",
    "GET /v1/organizations/{}/desks/{}/worklist/{}",
    "PATCH /v1/organizations/{}/desks/{}/worklist/{}",
    "POST /v1/organizations/{}/desks/{}/worklist/{}:take",
    "POST /v1/organizations/{}/desks/{}/worklist/{}:close",
    "POST /v1/organizations/{}/desks/{}/worklist:claim",
    "POST /v1/organizations/{}/desks/{}/worklist:sync",
    "GET /v1/deployments/{}",
    "POST /v1/deployments/{}:update",
    "DELETE /v1/deployments/{}",
    "POST /v1/deployments/{}:restart",
    "POST /v1/deployments/{}:redeploy",
    "POST /v1/deployments/{}:retry",
    "POST /v1/deployments/{}:cancel",
    "POST /v1/deployments/{}:suspend",
    "POST /v1/deployments/{}:resume",
    "POST /v1/deployments/{}:editParameters",
    "POST /v1/deployments/{}:rotateCredential",
    "POST /v1/deployments/{}:setIdleStop",
    "GET /v1/deployments/{}/idle-stop",
    "GET /v1/deployments/{}/releases",
    "GET /v1/deployments/{}/metrics",
    "GET /v1/deployments/{}/credentials",
    "POST /v1/deployments/{}/credentials/{}:reveal",
    "GET /v1/replicas",
    "GET /v1/replicas/{}",
    "POST /v1/replicas/{}:restart",
    "POST /v1/deployments/{}:rollback",
    "GET /v1/deployments/{}/replicas",
    "GET /v1/deployments/{}/activity",
    "GET /v1/deployments/{}/log-entries",
    "GET /v1/catalog/listings",
    "GET /v1/catalog/listings:search",
    "GET /v1/catalog/listings/{}",
    "GET /v1/catalog/listings:bySlug",
    "GET /v1/catalog/listings/{}/cost-estimate",
    "GET /v1/blueprints/{}/versions/{}/deploy-form",
    "POST /v1/organizations/{}/deployments:cloneFromListing",
    "GET /v1/reference/compute-profiles",
    "POST /v1/sessions",
    "POST /v1/sessions/current:refresh",
    "DELETE /v1/users/me/sessions/{}",
]
for volumes in ("volumes", "shared-volumes"):
    OPERATIONS += [
        f"GET /v1/organizations/{{}}/{volumes}",
        f"GET /v1/organizations/{{}}/deployments/{{}}/{volumes}",
        f"POST /v1/organizations/{{}}/deployments/{{}}/{volumes}",
        f"GET /v1/{volumes}/{{}}",
        f"DELETE /v1/{volumes}/{{}}",
        f"POST /v1/{volumes}/{{}}:retry",
    ]
for library in LIBRARIES:
    OPERATIONS += [
        f"GET /v1/organizations/{{}}/{library}",
        f"POST /v1/organizations/{{}}/{library}",
        f"POST /v1/organizations/{{}}/{library}:validate",
        f"POST /v1/organizations/{{}}/{library}:cloneFromListing",
        f"GET /v1/{library}/{{}}",
        f"PATCH /v1/{library}/{{}}",
        f"DELETE /v1/{library}/{{}}",
        f"GET /v1/{library}/{{}}/versions",
        f"POST /v1/{library}/{{}}/versions",
        f"GET /v1/{library}/{{}}/versions/{{}}",
        f"PUT /v1/{library}/{{}}/versions/{{}}",
        f"POST /v1/{library}/{{}}/versions/{{}}:publish",
        f"POST /v1/{library}/{{}}/versions/{{}}:withdraw",
        f"GET /v1/{library}/{{}}/versions/{{}}/usage",
    ]


REF = "#/components/schemas/"
# Lists of schemas, one schema, and what is copied as it is.
MANY, ONE, PLAIN = ("anyOf", "oneOf", "allOf"), ("items", "additionalProperties"), ("type", "enum", "const", "format")


def cut(schema: dict | bool, found: set[str]) -> dict | bool:
    """The schema without its prose and limits. Adds the names it refers to."""
    if isinstance(schema, bool):
        return schema
    if "$ref" in schema:
        found.add(schema["$ref"].removeprefix(REF))
        return {"$ref": schema["$ref"]}
    kept = {key: schema[key] for key in PLAIN if key in schema}
    if schema.get("required"):
        kept["required"] = sorted(schema["required"])
    if "properties" in schema:
        kept["properties"] = {
            name: {} if name == "document" else cut(part, found) for name, part in schema["properties"].items()
        }
    kept.update({key: [cut(part, found) for part in schema[key]] for key in MANY if key in schema})
    kept.update({key: cut(schema[key], found) for key in ONE if key in schema})
    return kept


def body(content: dict, found: set[str]) -> dict:
    return {"content": {"application/json": {"schema": cut(content["application/json"]["schema"], found)}}}


def main() -> None:
    source, version = Path(sys.argv[1]).read_bytes(), sys.argv[2]
    out, operations = OUT, OPERATIONS
    if sys.argv[3:] == ["desk-work"]:
        out, operations = RECORDS_OUT, RECORDS_OPERATIONS
    spec = json.loads(source)
    schemas = spec["components"]["schemas"]
    paths = {re.sub(r"\{[^}]*\}", "{}", path): item for path, item in spec["paths"].items()}
    found: set[str] = set()
    kept_paths: dict[str, dict] = {}
    for name in operations:
        method, path = name.split(" ")
        operation = paths[path][method.lower()]
        status, answer = next((code, r) for code, r in operation["responses"].items() if code.startswith("2"))
        kept = {
            "operationId": operation["operationId"],
            "parameters": [
                {"name": p["name"], "in": p["in"], "schema": cut(p["schema"], found)}
                for p in operation.get("parameters", ())
                if p["in"] == "query"
            ],
            "responses": {status: body(answer["content"], found) if "content" in answer else {}},
        }
        if "requestBody" in operation:
            kept["requestBody"] = body(operation["requestBody"]["content"], found)
        kept_paths.setdefault(path, {})[method.lower()] = kept
    kept_schemas: dict[str, dict] = {}
    while missing := sorted(found - kept_schemas.keys()):
        kept_schemas.update({name: cut(schemas[name], found) for name in missing})
    contract = {
        "source": "platform-api/contracts/openapi/public.json",
        "version": version,
        "sha256": hashlib.sha256(source).hexdigest(),
        "paths": kept_paths,
        "components": {"schemas": kept_schemas},
    }
    out.write_text(json.dumps(contract, indent=1, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
