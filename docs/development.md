# Developing Baton3D

Baton3D builds with the Go standard library. The Go tests use temporary workspaces and synthetic control definitions. They run without Blender, a GPU, third-party Go modules or a user's scene files.

## Local checks

Run these commands from the repository root with Go 1.22 or later.

```sh
gofmt -l main.go internal web
go test -count=1 ./...
go vet ./...
go build -trimpath -o bin/baton3d .
```

On Windows use `go build -trimpath -o bin/baton3d.exe .`. With a supported C toolchain, run `go test -race ./...` to exercise the concurrent handoff queue. To check the optional SSH helper and the browser scripts, use Bash and Node.js.

```sh
bash -n scripts/run_remote.sh
node --check web/panel/panel.js
node --check web/codex/client.js
```

## Runtime boundaries

- `main.go` handles CLI dispatch. `internal/config` resolves the installation and environment settings.
- `internal/mcp` handles stdio JSON-RPC. The host name selects the embedded toolset or the Codex review flow.
- `internal/server` coordinates scene changes, rendering, exports and review sessions. A browser token authorizes edits. A separate receiver token authorizes collection and acknowledgment.
- `internal/tuning` converts a full panel state to ordered Blender property changes and direction text. `internal/jsonx` contains JSON helpers shared across packages.
- `internal/blender` starts the worker in `scripts/worker.py`. Python runs inside Blender. Worker replies use a fixed prefix to distinguish them from Blender log output.
- `web/embed.go` assembles the HTML, CSS, JavaScript and bundled Three.js license. Local files in the installation take precedence while developing. The embedded assets also work without a disk copy of `web/`.

## Testing a new project

1. Follow the [scene contract](../scenes/README.md) in a disposable workspace. Use a unique scene ID.
2. Start an MCP client with that directory as its working directory. Run the binary with `mcp --workspace --dir <installation>`. The installation provides the worker and web assets. The session directory owns `scenes/` and `output/`.
3. Call `preview_scene` with the scene ID and open its returned URL. Use `wait_for_handoff` with the returned session. Adjust a control and submit. Confirm that the returned directory contains the matching preview, state, feedback and saved project.
4. Submit a second change on the same page. Pass the previous `revision` as `after` and verify that the next revision arrives once.
5. For embedded hosts, run the standalone server and open [the mock host](http://127.0.0.1:8770/dev/host). Check the `ui/message` and `ui/update-model-context` events.

Use a separate workspace for private projects. Git ignore rules apply inside this repository only. Review `git diff --cached --stat` and `git diff --cached --check` before committing. Keep personal scene definitions, outputs, binaries, local credentials and host configuration out of commits.
