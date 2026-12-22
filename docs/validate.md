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

First each document's YAML and structure, in full: the `structural` scope of the
core specification. A document that passes is then checked by these rules:

| Rule | What it requires |
|---|---|
| `CORE-ITEM-001` | The slug is the project's slug, or the directory's name outside a project |
| `CORE-ITEM-002` | Every YAML file of the directory parses |
| `BP-ID-003` | A blueprint uses every component document beside it |
| `BP-REF-004`, `BP-REF-005` | A `componentRef` that is a path leads to a file, inside the directory |
| `LIST-ITEM-001`, `LIST-ITEM-002` | A listing's `itemType` matches the documents beside it |
| `LIST-MEDIA-001` to `LIST-MEDIA-004` | Each image exists, is inside the directory, is used by one screenshot only and is not too large. This includes the images in Markdown fields |
| `PROJ-LOC-001`, `PROJ-IMG-002` | The config is in `.musher/`, and each key of `images` names one component document |

It does not decide the specifications' other rules, such as those about Markdown,
bindings, parameters and schedules, or anything that depends on the platform. **A
document that passes here can still be refused on publishing.**

Some rules cannot be decided yet, and are listed as deferred. That is not an
error:

- `BP-REF-003`: a component has a `build` and no image until it is built.
- `BP-REF-002`: a component comes from a catalog, so its contract is not here.
- Any rule that needs the directory, for a document that is checked alone.

## Output and exit codes

Each problem is one line on stdout. Everything else goes to stderr.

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
| `validationScope` | Always `structural`: the largest scope checked in full |
| `rules` | The rules decided beyond that scope |
| `documents[]` | `file`, `kind` (`""` when unknown), `status`, `diagnostics` and `deferred` of each document |
| `documents[].diagnostics[]` | `code`, `severity`, `phase`, `path` (a JSON Pointer), `message`, and `file`, `line`, `column` and `related` when known |
| `documents[].deferred[]` | `rule`, `path` and `missing`, which names what the rule needs |
| `incomplete[]` | Each `.musher/` with no `config.yaml` that a search found |
| `skipped[]` | `file` and `reason` |

A `file` uses forward slashes on every system. Match on `code`, `phase` and `path`, which the specifications define. A `message`
can change, and never holds a configuration value. When a path is unusable
(exit code 64, or a path that is itself a project with no config) stdout is empty and the reason is on
stderr.
