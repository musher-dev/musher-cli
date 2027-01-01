# Our config reader beside viper

The CLI read its settings with viper 1.21 until musher-cli#331. A config file that somebody has must keep its meaning, so
these tests ask viper itself. CI does not run them: they are for a change to `internal/config/settings.go`.

```bash
cd test/viper
go test -v -count=1 ./...                    # the samples, and 12,000 random files: some minutes
go test -v -run Random -files 60000 ./...    # more random files
```

| Test | Does |
| --- | --- |
| `TestViperGaveTheSamples` | Takes the last version of `internal/config` that used viper from the git history, gives it today's samples and runs them. So every answer in `samples.json` is viper's. For a new sample it prints the answer to add |
| `TestRandomFilesAreReadAlike` | Makes odd config files, profiles and variables, and compares all that both read, and the file that `config set` writes |

viper reads some files one way or the other, by chance. There our answer must be one of those that viper gives.

What `config.yaml` as a folder does is not compared: viper passed over it, and we warn.
