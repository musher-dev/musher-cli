# .config

Tool configuration, one file per tool.

| File | Tool | What it configures | Caller |
| --- | --- | --- | --- |
| `mise/config.toml` | mise | The pinned CLIs the title check runs | `.github/workflows/validate-pull-request.yml` through jdx/mise-action |
| `mise/mise.lock` | mise | Each pin's download URL and checksum | mise, with `MISE_LOCKED=1` |
| `commits/committed.toml` | committed | The commit types and scopes a pull request title may use | `.github/workflows/validate-pull-request.yml` |
