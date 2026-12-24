#!/usr/bin/env python3
"""Extract what this CLI uses of platform-api's public OpenAPI file.

The whole file is 2.7 MB; internal/client/contract_test.go needs only the names
of the fields its routes take and answer. To move to another platform-api
release:

  git -C <platform-api> show vX.Y.Z:platform-api/contracts/openapi/public.json > public.json
  python3 scripts/public_contract.py public.json X.Y.Z
"""

import hashlib
import json
import re
import sys
from pathlib import Path

OUT = Path(__file__).resolve().parent.parent / "internal/client/testdata/public-contract.json"
LIBRARIES = ("components", "blueprints")
OPERATIONS = [
    "GET /v1/organizations",
    "GET /v1/organizations/{}/deployments",
    "GET /v1/organizations/{}/deployments:byName",
    "POST /v1/organizations/{}/deployments:deployBlueprint",
    "GET /v1/organizations/{}/deployments/{}/endpoints",
    "GET /v1/organizations/{}/environments",
    "GET /v1/organizations/{}/registry-credentials",
    "GET /v1/organizations/{}/desks",
    "GET /v1/organizations/{}/desks/{}",
    "POST /v1/organizations/{}/desks/{}/staffings",
    "POST /v1/organizations/{}/desks/{}/staffings/{}:end",
    "GET /v1/organizations/{}/desk-staffings/mine",
    "GET /v1/organizations/{}/desks/{}/work",
    "POST /v1/organizations/{}/desks/{}/work",
    "POST /v1/organizations/{}/desks/{}/work/{}:end",
    "GET /v1/deployments/{}",
    "POST /v1/deployments/{}:update",
    "POST /v1/deployments/{}:redeploy",
    "POST /v1/deployments/{}:rollback",
    "GET /v1/deployments/{}/replicas",
    "GET /v1/deployments/{}/activity",
    "GET /v1/deployments/{}/log-entries",
    "GET /v1/catalog/listings:bySlug",
    "GET /v1/catalog/listings/{}/cost-estimate",
    "GET /v1/blueprints/{}/versions/{}/deploy-form",
    "POST /v1/organizations/{}/deployments:cloneFromListing",
    "GET /v1/reference/compute-profiles",
    "POST /v1/sessions",
    "POST /v1/sessions/current:refresh",
]
for library in LIBRARIES:
    OPERATIONS += [
        f"GET /v1/organizations/{{}}/{library}",
        f"POST /v1/organizations/{{}}/{library}",
        f"POST /v1/organizations/{{}}/{library}:validate",
        f"GET /v1/{library}/{{}}/versions",
        f"POST /v1/{library}/{{}}/versions",
        f"GET /v1/{library}/{{}}/versions/{{}}",
        f"PUT /v1/{library}/{{}}/versions/{{}}",
        f"POST /v1/{library}/{{}}/versions/{{}}:publish",
    ]


def fields(schema: dict, schemas: dict, seen: tuple = ()) -> dict | None:
    """The schema's fields as a tree; None where there are none to name."""
    if "$ref" in schema:
        name = schema["$ref"].rsplit("/", 1)[-1]
        return None if name in seen else fields(schemas[name], schemas, (*seen, name))
    if "items" in schema:
        return fields(schema["items"], schemas, seen)
    found = {k: fields(v, schemas, seen) for k, v in schema.get("properties", {}).items()}
    for part in (*schema.get("allOf", ()), *schema.get("anyOf", ()), *schema.get("oneOf", ())):
        found.update(fields(part, schemas, seen) or {})
    return found or None


def main() -> None:
    source, version = Path(sys.argv[1]).read_bytes(), sys.argv[2]
    spec = json.loads(source)
    schemas = spec["components"]["schemas"]
    paths = {re.sub(r"\{[^}]*\}", "{}", path): item for path, item in spec["paths"].items()}
    operations = {}
    for name in OPERATIONS:
        method, path = name.split(" ")
        operation = paths[path][method.lower()]
        body = operation.get("requestBody", {}).get("content", {}).get("application/json")
        answer = next(r for code, r in operation["responses"].items() if code.startswith("2"))
        operations[name] = {
            "request": fields(body["schema"], schemas) if body else None,
            "response": fields(answer["content"]["application/json"]["schema"], schemas),
        }
    record = {
        "source": "platform-api/contracts/openapi/public.json",
        "version": version,
        "sha256": hashlib.sha256(source).hexdigest(),
        "operations": operations,
    }
    OUT.write_text(json.dumps(record, indent=1, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
