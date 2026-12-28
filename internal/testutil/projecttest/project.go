// Package projecttest is a project to build and deploy, and the platform and the builder
// it is deployed with, for the tests of the commands and of the home screen.
package projecttest

import (
	"maps"
	"testing"

	"github.com/musher-dev/musher-cli/internal/testutil"
)

// The documents of the shop, a project whose one component is built.
const (
	Config = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {shop: ghcr.io/acme/shop}}
`
	TwoNodesBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    jobs: {componentRef: ./components/worker.yaml, compute: {profile: general.standard.small}}
    web:
      componentRef: ./components/shop.yaml
      compute: {profile: general.standard.small}
      bindings: {apiKey: {parameter: apiKey}}
  parameters: {apiKey: {ui: {label: API key}}}
`
	TwoImagesConfig = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {shop: ghcr.io/acme/shop, worker: ghcr.io/acme/worker}}
`
	Blueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    web:
      componentRef: ./components/shop.yaml
      compute: {profile: general.standard.small}
      exposure: {http: PUBLIC}
      bindings: {apiKey: {parameter: apiKey}}
  parameters:
    apiKey: {ui: {label: API key}}
`
	Component = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves the shop.}
spec:
  type: SERVICE
  workload:
    build: {dockerfile: Dockerfile, arguments: {MODE: release}}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
    health: {readiness: {tcp: {endpoint: http}}}
  contract:
    inputs:
      apiKey: {description: The key., schema: {type: string}, sensitive: true, target: {envVar: API_KEY}}
`
	Worker = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Works.}
spec:
  type: WORKER
  workload:
    build: {dockerfile: worker.Dockerfile}
`
)

// InShop writes the shop, adds or replaces the given files, and makes its root the
// working directory. An empty file is removed.
func InShop(t *testing.T, changes map[string]string) string {
	t.Helper()

	files := map[string]string{
		".git/HEAD": "ref", ".musher/config.yaml": Config, ".musher/blueprint.yaml": Blueprint,
		".musher/components/shop.yaml": Component, "Dockerfile": "FROM scratch\n", "worker.Dockerfile": "FROM scratch\n",
	}

	maps.Copy(files, changes)
	maps.DeleteFunc(files, func(_, content string) bool { return content == "" })

	root := t.TempDir()
	testutil.WriteTree(t, root, files)
	t.Chdir(root)

	return root
}

// App is the files of a project of its own, which builds one image.
func App(slug string) map[string]string {
	return map[string]string{
		".musher/config.yaml": "specVersion: v2\nkind: PROJECT\nmetadata: {slug: " + slug + "}\n" +
			"spec: {images: {" + slug + ": ghcr.io/acme/" + slug + "}}\n",
		".musher/blueprint.yaml": "specVersion: v2\nkind: BLUEPRINT\nmetadata: {slug: " + slug + ", revision: 1, description: An app.}\n" +
			"spec: {nodes: {" + slug + ": {componentRef: ./components/" + slug + ".yaml}}}\n",
		".musher/components/" + slug + ".yaml": "specVersion: v2\nkind: COMPONENT\nmetadata: {revision: 1, description: Serves the app.}\n" +
			"spec:\n  type: SERVICE\n  workload:\n    build: {dockerfile: Dockerfile, arguments: {NODE_ENV: production}}\n" +
			"    endpoints: {http: {protocol: HTTP, targetPort: 3000}}\n",
	}
}

// RetiredFile is a musher.yaml, which nothing reads but init.
const RetiredFile = `apiVersion: musher.dev/v1
kind: App
metadata:
  name: web
spec:
  workload:
    build:
      repository: ghcr.io/acme/web
      dockerfile: Dockerfile
`
