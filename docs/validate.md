# Checking documents with `musher validate`

`musher validate` checks Musher documents on your machine, against the
[specifications](https://specifications.musher.dev) this version of the CLI was
built with. It sends nothing over a network and needs no login. This page is the
reference for what it reads, what it decides, its exit codes and its JSON.

## What it reads

| You run | It checks |
|---|---|
| `musher validate` | The project around the current directory: the nearest `.musher/` |
| `musher validate <directory>` | The directory's `.musher/`; or the directory itself, if it holds a `blueprint.yaml`, `listing.yaml` or `agent.yaml`; or every project and item below it, if it is neither |
| `musher validate <file>` | That one document |

Several paths can be given at once.

A project is a directory with a `.musher/config.yaml`. The search for one goes up
from the current directory, stops at the root of the git repository, and never
uses the home directory. A `.musher/` with no `config.yaml` is an unfinished
project, and is an error. `musher build`, `musher deploy`, `musher status` and
`musher logs` look for a project the same way. [`musher init`](../README.md#a-project-in-musher)
writes one.

`musher validate catalog hosted-agents` therefore checks a whole repository of
projects, whatever its directories are called. The search below a directory:

- goes to any depth, in the order of the paths, and also below a project it
  finds;
- leaves out `node_modules` and hidden directories, and follows no symbolic link;
- lists a `.musher/` with no `config.yaml` as incomplete, does not check its
  documents, and goes on with the rest. The command then exits 11.

In a project or an item, every `.yaml` and `.yml` file is read except those under
`media/`. A file with no `specVersion` that is not a Musher document is listed as
skipped, and so is a directory that cannot be read. A symbolic link that leads
out of the directory is not followed.

`blueprint.yaml`, `listing.yaml`, `agent.yaml` and `.musher/config.yaml` are
checked against the files around them. A blueprint in a file of another name is
checked alone, because nothing says which directory it belongs to.

## What it decides

First each document's YAML and structure. A document that passes is then held to
every rule of the specifications' `semantic` phase. Together these are the
`document` scope of the core specification: what makes a document valid before it
is published. `--json` lists the rules by ID. They are about:

| Family | What the rules cover |
|---|---|
| Core | The slug is the project's, or the directory's name outside a project. Every YAML file of the directory parses. Placeholders are written correctly, in a namespace their field permits |
| Component | Endpoints, probes, inputs and build secrets that are named exist and fit. Mount paths are clear of each other. Schedules, time limits and compute figures make sense. Value schemas are valid, and defaults and outputs satisfy them. No secret is written in the document |
| Blueprint | Each component file exists, is valid, is used and has what a published one needs. Nodes carry the compute and volumes their component asks for. A public HTTP, HTTPS, WS or GRPC endpoint has a readiness probe. Bindings, parameters, connections, exports, mounts and the start order lead to something that fits, with no circle |
| Listing | `itemType` matches the documents beside it. Markdown has no raw HTML, only `https`, `http`, `mailto` and `#` links, and only images of the item. Each image exists, is inside the directory and is not too large |
| Agent | Channels, accounts and credentials that are named are declared, and the front door is a channel the agent reads. The listing's rules about Markdown and images hold too |
| Project | The config is in `.musher/`, and each key of `images` names one component document |

What needs the platform is not decided here: the specifications' `admission` and
`resolution` phases. Among those are whether a compute profile, a licence or a
listing exists, whether a revision is new, the pixel size of an image, and what a
document must hold before it is published by itself. **A document that passes here
can still be refused on publishing.**

Some rules cannot be decided yet, and are listed as deferred. That is not an
error:

- `BP-REF-003`: a component has a `build` and no image until it is built.
- `BP-REF-002`: a component comes from a catalog, so its contract is not here, and
  no rule that reads it is decided for that node.
- Any rule that needs the directory, for a document that is checked alone.

A warning, whose code starts with `WARN_`, is something the specifications advise
against. It never makes a document invalid.

### A project that is not finished

`musher init` leaves out what it cannot know, and lists it. `validate` reports it as
an error, because a blueprint without it cannot be published:

- `ERR_COMPUTE_REQUIRED`: a node has no `compute.profile`. `musher init` writes one
  unless it is offline. Until there is one, `musher deploy` runs
  such a node on your `deploy.size` setting, or else on the platform's recommended
  profile.
- `ERR_INVALID_DEPENDENCY` with "is not finished": a component lacks something, such
  as the command of a `JOB`, the endpoint of a `SERVICE`, or the description of an
  input.

`musher init`, `musher build` and `musher deploy` go on with a project whose only
errors are these. The platform then decides about the second.

## Output and exit codes

Each problem is one line on stdout. Everything else goes to stderr. A blueprint
that is invalid only because a component file is has no line of its own when that
file's problems are listed; `--json` has its diagnostic.

```text
.musher/blueprint.yaml:4:3: error: must be the project's slug, which config.yaml states [ERR_SLUG_MISMATCH /metadata/slug]
```

| Exit code | Meaning |
|---|---|
| 0 | Nothing is wrong. Rules may be deferred |
| 11 | A document is invalid, or a project has no `config.yaml` |
| 64 | A path names nothing to check, or there is no project here |

With `--json`, stdout is one object:

| Field | Meaning |
|---|---|
| `status` | `INVALID` if any document is, or a project is incomplete; otherwise `INCOMPLETE` if a rule was deferred; otherwise `VALID` |
| `validationScope` | Always `document`: the largest scope checked in full |
| `rules` | The rules of the semantic phase that are decided |
| `documents[]` | `file`, `kind` (`""` when unknown), `status`, `diagnostics` and `deferred` of each document |
| `documents[].diagnostics[]` | `code`, `severity`, `phase`, `path` (a JSON Pointer), `message`, and `file`, `line`, `column` and `related` when known |
| `documents[].deferred[]` | `rule`, `path` and `missing`, which names what the rule needs |
| `incomplete[]` | Each `.musher/` with no `config.yaml` that a search found |
| `skipped[]` | `file` and `reason` |

A `file` uses forward slashes on every system. Match on `code`, `phase` and `path`, which the specifications define. A `message`
can change, and never holds a configuration value. When a path is unusable
(exit code 64, or a path that is itself a project with no config) stdout is empty and the reason is on
stderr.
