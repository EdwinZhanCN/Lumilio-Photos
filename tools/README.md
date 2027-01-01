# Repository tools

A Go module (`lumilio.dev/tools`) of commands the repository's tasks and the
E2E stack run. None of them is part of the shipped server.

| Command | Run by | What it does |
| --- | --- | --- |
| `assetslock` | `task assets:check`, `assets:verify`, `assets:reconcile` | owns the Lumilio-Assets pin in `assets.lock.json` |
| `lumenlock` | `task lumen:check`, `lumen:verify`, `lumen:sync` | owns the Lumi release pin in `lumen.lock.json` and the Lumi image of `deploy/compose` |
| `terminology` | `task terminology:check` | checks product vocabulary in the client, the user manual, the READMEs and the API contract |
| `devstate` | `task dev:config`, `dev:clean`, `dev:reset`, `dev:purge` | owns the repository-local `.local/dev` state of the development server |
| `dylibbundle` | `task desktop:package` on macOS | copies the Homebrew libraries `lumilio-server`, `ffmpeg` and `ffprobe` load into the app and points them at the copies |
| `dllbundle` | `task desktop:package` on Windows | puts `lumilio-server`, ffmpeg and the MSYS2 DLLs they load into the app |
| `fakelumen` | the E2E stack (`e2e/support/fakelumen.Dockerfile`) | a record/replay Home Native node for ML inference |
| `fakeollama` | the E2E stack (`e2e/support/fakeollama.Dockerfile`) | a deterministic, keyless Ollama endpoint for the Agent |

Tools that read the server's internal packages live in the server module
instead (`server/tools`), because Go keeps `internal/` private to it.

```sh
cd tools
go vet ./... && go test ./...
```
