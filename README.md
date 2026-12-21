<div align="center">
  <img src="web/panel/logo.svg" alt="" width="76" height="76" />
  <h1>Baton3D · 三维指挥棒</h1>
  <p><strong>You conduct the look. AI &amp; Blender play the notes.</strong><br />A lightweight visual tuning and direction-handoff bridge between AI agents and Blender.</p>
  <p><img src="https://img.shields.io/badge/version-0.0.1-f1b55f?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/Blender-4.x%20%2F%205.x-EA7600?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/MCP_Apps-ext--apps-7ccf9a?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/License-Apache_2.0-4c8bf5?style=flat-square&labelColor=17181b" alt="" height="20" /></p>
  <p><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>
</div>

---

## Overview

AI coding agents can generate full Blender scenes, yet refining the final look remains painful for non-3D users:

- Opening Blender's full interface exposes thousands of technical shader, lighting, and camera parameters.
- Describing fine visual tweaks in pure text ("a touch glossier", "shift the subject slightly right", "warmer rim light") burns tokens and introduces drift across iterations.

**Baton3D** sits between your AI assistant and a persistent headless Blender worker as a single, zero-dependency Go binary:

1. **AI delivers a scene and a control contract** — a `.blend` file plus a declarative `scenes/<name>/panel.json` defining human-readable controls and stageable objects.
2. **You visually conduct the look** — adjust materials, colors, lighting rig angle, camera framing, object staging, compound camera motion, and 3D pin notes with fast local or remote Cycles GPU previews (**0 LLM tokens spent during tuning**).
3. **Export directly or hand direction back to AI** — render final 1080p/4K PNGs or 24 fps H.264 MP4s on the spot, or send a structured creative-direction handoff (`preview.jpg`, `state.json`, `scene_user.blend`, `feedback.md`, and reference images) straight back into the active conversation.

```mermaid
flowchart LR
    Host["AI Host / Browser<br/>Antigravity · Claude Desktop · Codex · Web"] <-->|"MCP Apps (stdio)<br/>or Local HTTP"| Core["baton3d<br/>Single Go Binary<br/>Embedded UI + RNA Resolver"]
    Core <-->|"JSON-lines Pipe<br/>Local or Persistent SSH"| Blender["Persistent Blender Worker<br/>Headless Cycles GPU<br/>OptiX · Metal · CUDA · HIP"]
    Core -.->|"Handoff Bundle / Finals"| Output["output/<br/>handoff/ · final/ · refs/"]
```

---

## Why Baton3D?

| Dimension | Raw Blender MCP | Web Three.js Previewers | **Baton3D** |
| :--- | :--- | :--- | :--- |
| **Control Model** | Raw `bpy` / tool calls driven by LLM | Fixed viewer controls | Scene-authored declarative controls (`panel.json`) + universal 3D stage |
| **Preview Fidelity** | Full Cycles, but slow prompt-rebuild loop | Fast raster, cannot match Cycles lighting/shaders | Real Cycles GPU previews + camera-matched Three.js spatial whitebox (`0 px` drift) |
| **Tuning Cost** | LLM round-trip per tweak | Low, disconnected from Blender scene | **0 LLM tokens** while tuning; persistent warm Blender process |
| **Handoff Semantics** | Chat text only | Manual screenshots / descriptions | Creative direction diff + 3D world-space raycast pins + `.blend` snapshot + refs |
| **Host Delivery** | Tool responses only | External browser tab | Embedded **MCP App** (Antigravity / Claude Desktop), **Codex** live-wait flow, or standalone Web UI |

---

## Key Features

### Visual Tuning Panel
- **Materials & Custom Color Picker**: Multi-property `0–100` sliders bound to Blender RNA paths, preset swatches with an automatic sRGB-to-linear `#rrggbb` color picker, and material reference image attachments.
- **Lighting & Orbit Rig**: Global lighting sliders plus an interactive overhead orbit ring in the 3D whitebox to rotate the entire light rig around the subject.
- **Camera Framing & Decoupled Perspective**: Orbit, dolly, and pan in a 1:1 camera-matched Three.js proxy. **Distance** and **Perspective (focal length)** are decoupled—changing perspective automatically compensates camera distance (dolly-zoom) so subject scale stays constant.
- **Direct On-Canvas Object Staging**: Decimated whitebox meshes (`< 2,500` triangles/object) are exported automatically from `.blend` in under a second—no separate proxy modeling required. Click any object to translate on the tabletop, rotate (`↻`), scale (`⤢`), lift (`↕` with drop-line and ground projection), hide, reset, or **split/merge** composite props defined via `parts`.
- **Compound Camera Motion**: Build multi-segment continuous camera moves by stacking composable motions per segment (push, pull, orbit left/right, rise, drop, truck left/right) with per-segment duration and easing curves. Includes timeline scrubbing, a top-down trajectory minimap with equal-time markers, 8 fps Cycles strip previews, and 24 fps H.264 MP4 export.
- **3D Raycast Pins & Reference Images**: Click anywhere on a Cycles preview to attach a note—Blender raycasts the exact object name and world-space `(x, y, z)` coordinates in meters. Pins re-project automatically when cameras or objects move, and accept pasted or uploaded reference images.
- **Configurable Preview Quality & Direct Final Export**: Switch between `480p`, `720p`, `1080p`, `4K`, or custom resolution/sample presets with measured/estimated render times. Export final **1080p / 4K PNGs (256 samples)** and **720p / 1080p 24 fps H.264 MP4s** asynchronously in the background using Blender's built-in encoder.

### Cross-Host & Cross-Platform Architecture
- **Single Go Binary**: Built strictly on Go's standard library (zero third-party Go modules). Embeds the tuning panel (`web/panel/`), `three.min.js` (r128, MIT), and Codex review assets directly inside the executable.
- **No External Python Needed**: Blender worker scripts (`scripts/worker.py`, `scripts/bridge_common.py`) execute inside Blender's bundled Python interpreter.
- **Local or Remote GPU Rendering**: Runs locally on macOS (Metal), Windows (OptiX/CUDA), or Linux, or connects from a thin laptop to a remote GPU workstation over a single persistent SSH connection (`--remote`).
- **Safe RNA-Only Binding**: Tuning controls read and write properties strictly via `bpy.data.path_resolve`—no arbitrary Python evaluation during interactive tuning.

---

## Quick Start

### Option 1: Let Your AI Agent Install It (Recommended)

No manual setup required — copy and paste the prompt below directly to **Claude, Codex (GPT), or Antigravity (Gemini)**:

```text
Please install and connect Baton3D (https://github.com/wallen0322/baton3d.git) to our current AI client:
1. Clone the repository into a local folder (or use the current directory if already cloned), keeping the `scripts/` folder alongside the workspace.
2. Check that Go 1.22+ and Blender 4.x/5.x are available; if Blender is in a non-default path, configure `BATON3D_BLENDER`.
3. Run `go test ./...`, build the binary (`baton3d` on macOS/Linux, `baton3d.exe` on Windows), and verify `./baton3d version`.
4. Detect which host we are running in (Antigravity, Claude Desktop, or Codex) and register the MCP server following README.md (using absolute paths for both the binary and `--dir`).
5. Once connected, follow `scenes/README.md` to create a quick sample scene (a `.blend` file + matching `panel.json` under `scenes/<id>/`) and open it in Baton3D so I can test visual tuning right away.
```

> **Daily usage prompt:** Once installed, kick off any new 3D project in one sentence:
> ```text
> Build a Blender 3D scene of <your idea>, save it with a matching panel.json under scenes/<id>/ per scenes/README.md, and open it in Baton3D so I can conduct materials, lighting, and framing.
> ```

---

### Option 2: Manual Setup

#### Prerequisites
- **Go 1.22+** (to build from source)
- **Blender 4.x or 5.x** (tested on Blender 5.3.1 with Cycles GPU)

#### 1. Build

```bash
# macOS / Linux
go build -o baton3d .

# Windows (PowerShell)
go build -o baton3d.exe .
```

Verify the binary:

```bash
./baton3d version
# baton3d 0.0.1
```

#### 2. Run Locally (Standalone Web UI)

A fresh checkout starts empty. Ask your agent to create a scene or follow the [scene contract](scenes/README.md) to put a `.blend` file and `panel.json` under `scenes/<id>/`. Reload the panel to pick up the first scene. Keep the `scripts/` directory alongside the installation for Blender.

```bash
# macOS / Linux
./baton3d

# Windows
.\baton3d.exe
```

Open **`http://127.0.0.1:8770/`** in your browser. If Blender is not in a standard install path, set `BATON3D_BLENDER`.

#### 3. Run with a Remote GPU Workstation (SSH)

If your AI desktop client runs on a laptop (e.g., macOS) and your GPU machine runs Windows/Linux reachable via SSH alias `win`:

```bash
# Push scripts, scenes, and initial .blend files to the render host
./scripts/run_remote.sh push

# Start Baton3D with the Blender worker running remotely over SSH
./baton3d --remote
```

Then open **`http://127.0.0.1:8770/`**. Override defaults with `BATON3D_RENDER_HOST`, `BATON3D_REMOTE_DIR`, and `BATON3D_REMOTE_BLENDER`.

> **macOS note:** If an app-hosted terminal returns `No route to host` when connecting over LAN, grant **Local Network** permission in *System Settings → Privacy & Security → Local Network* or run from Apple Terminal.

---

## Privacy and workspace boundaries

- Open projects from trusted sources. The worker disables Blender script auto-execution and resolves the project file inside the chosen workspace. This does not sandbox Blender or its external assets.
- The local HTTP service listens on loopback. Keep review links private. In Codex workspace mode, the browser can edit a review, while the MCP process creates the review and receives the result.
- Your AI host may receive the preview, instructions, file paths and handoff metadata. The SSH helper's `push` operation copies the scripts, the scenes directory and top-level `output/*.blend` files to the configured host. Check the destination before using it.
- This repository ignores user scenes and outputs. If you work in another Git repository, review its ignore rules before committing there.

## AI Host Integrations

`baton3d mcp` uses stdio. The default mode reuses a local service with a matching version and workspace or starts a Blender worker on demand. The Codex configuration below manages browser connections per process.

### Antigravity (Embedded Side Aux Pane)

Baton3D registers `com.google.antigravity/ui` (`aux_pane`, `hideFloatingComposer: true`) on `open_tuner`, opening the visual tuner in Antigravity's side pane with zero-copy-paste handoff via `ui/message` and silent `ui/update-model-context` updates.

Plugin `mcp_config.json` example:

```json
{
  "mcpServers": {
    "tuner": {
      "command": "/absolute/path/to/baton3d",
      "args": ["mcp", "--dir", "/absolute/path/to/baton3d-workspace"]
    }
  }
}
```

> On Windows, provide the explicit absolute path to `baton3d.exe` in `"command"`.

### Claude Desktop (Embedded MCP App)

Register `baton3d mcp` in Claude Desktop's MCP configuration (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "baton3d": {
      "type": "stdio",
      "command": "/absolute/path/to/baton3d",
      "args": ["mcp", "--dir", "/absolute/path/to/baton3d-workspace"]
    }
  }
}
```

- Model calls `open_tuner` (optional `scene`) to mount the interactive panel in chat.
- Panel-to-Blender calls route through the app-only tool `tuner_api` (`visibility: ["app"]`) without consuming model turns.
- Clicking handoff populates the user composer via `ui/message` so the user can add a final note and press Enter to confirm.
- Model can inspect (`get_tuner_state`) or suggest preset adjustments (`set_tuner_state`).

### Codex (Session-Isolated Review & Live-Wait Flow)

When `baton3d mcp` detects a Codex client (`clientInfo.name` containing `codex`), it automatically switches to the Codex toolset (`preview_scene`, `open_tuner`, `wait_for_handoff`, `render_approved`, `get_tuner_state`, `set_tuner_state`) backed by session-isolated browser routes (`/codex#<token>` and `/codex/tune#<token>`):

```powershell
# Run once from the Baton3D installation. A busy port gets a separate loopback port.
codex mcp add baton3d `
  --env BATON3D_SERVICE_URL=http://127.0.0.1:8771 `
  --env PYTHONDONTWRITEBYTECODE=1 `
  -- "$PWD\baton3d.exe" mcp --workspace --dir "$PWD"
```

`--workspace` uses the working directory supplied by Codex for scenes and outputs. `--dir` locates program resources and the [panel guide](scenes/README.md). Sessions have independent handoffs. Files in the same workspace remain shared, so give new projects distinct scene IDs or use an empty folder for full isolation. Open the URL returned by the preview tool.

Workflow:
1. `preview_scene` renders the initial 1080p frame and returns a session URL with three choices: **Approve & Export**, **Tune Myself**, or **Ask AI to Revise**.
2. `wait_for_handoff` long-polls the session without blocking rendering and acknowledges each revision before marking the page as received.
3. Users can keep iterating on the same tab across multiple handoff revisions (`--after <revision>`).

To debug a standalone service manually, create a scene first and replace `project` with its directory name. The Codex setup above starts the service automatically.

```bash
# Terminal 1: start persistent service on port 8771
./baton3d serve --port 8771

# Terminal 2: open a review or tune session and wait for handoff
./baton3d review --port 8771 --scene project
./baton3d tune   --port 8771 --scene project
./baton3d wait   --port 8771 --after 1 <session-id>
```

---

## CLI & Environment Reference

### Commands

```text
baton3d [serve] [--remote] [--port 8770] [--scene <id>] [--dir <path>]
baton3d mcp     [--workspace] [--scene <id>] [--dir <path>]
baton3d review  [--port 8771] [--scene <id>] [--dir <path>]
baton3d tune    [--port 8771] [--scene <id>] [--dir <path>]
baton3d wait    [--port 8771] [--after <rev>] [--dir <path>] <session>
baton3d version
```

### Environment Variables

| Variable | Default | Purpose |
| :--- | :--- | :--- |
| `BATON3D_DIR` | CWD / binary dir | Workspace root containing `scenes/`, `scripts/`, and `output/` |
| `BATON3D_BLENDER` | Auto-detected | Path to local `blender` executable |
| `BATON3D_REMOTE` | `0` | Set to `1` in MCP mode to use remote SSH rendering when spawning an in-process worker |
| `BATON3D_RENDER_HOST` | `win` | SSH host alias for remote GPU worker |
| `BATON3D_REMOTE_DIR` | `D:/blendercache/baton3d` | Working directory on the remote render host |
| `BATON3D_REMOTE_BLENDER` | Blender 5.3 default path | Path to Blender executable on the remote render host |
| `BATON3D_SERVICE_URL` | `http://127.0.0.1:8770` | Shared endpoint, or the preferred loopback port for Codex workspace mode |

---

## Scene Contract (`panel.json`) & Handoff Bundle

See the [scene contract](scenes/README.md) for a minimal `panel.json`, control types, RNA bindings and staging fields.

### Handoff Directory Layout

Handoffs are written to `output/handoff/` in the active workspace. With remote rendering, the Blender snapshot stays on the render host at the same relative path.

```text
output/handoff/<revision-id>/
├── preview.jpg        # Exact preview matching submitted state
├── state.json         # Base state, user state, diff summary, resolved RNA values (status: direction_confirmed_not_final)
├── scene_user.blend   # Saved Blender snapshot with applied stage & parameters
├── feedback.md        # Concise first-person direction summary sent to the AI
└── pin1_ref.jpg       # Optional reference images attached to pins
```

---

## Benchmarks

Measured on **Windows · NVIDIA RTX 5060 Ti · Blender 5.3.1 (OptiX, OpenImageDenoise GPU, CPU compositor, persistent data)** at `960×540` preview unless noted:

| Operation | Time |
| :--- | :--- |
| 960×540 preview (32 samples, internal test scenes) | 0.2 – 0.8 s |
| Live 3D text change + re-render | 0.2 – 0.3 s |
| 3D raycast pin pick | Instant |
| Whitebox proxy export (8 objects, ~12k tris, 309 KB) | 0.7 s |
| Scene switch | 0.1 – 0.8 s |
| Preview scaling: 480p / 720p / 1080p / 4K | 0.7 / 1.5 / 3.2 / 17.6 s |
| Camera motion strip (32 frames @ 480×270, 12 spp) | 12.9 s |
| Direct final PNG export (1080p, 256 spp) | ~11 s |
| Direct final MP4 export (720p, 48 frames, 64 spp) | ~86 s (~1.7 s/frame) |
| Camera alignment error (Blender raycast → Three.js projection, 6 test points) | 0 px |

These figures are measurements from development. Resolution, samples, scene complexity and hardware affect timing.

---

## Project Layout & Development

| Path | Description |
| :--- | :--- |
| `main.go` · `internal/config/` | CLI, installation and workspace configuration |
| `internal/mcp/` | MCP transport, host tools and Codex handoff handling |
| `internal/server/` | HTTP, scene state, previews, exports and session queues |
| `internal/tuning/` · `internal/jsonx/` | Ordered property resolution and direction summaries |
| `internal/blender/` · `scripts/` | Persistent worker, Blender Python scripts and SSH tools |
| `web/` | Tuning panel, Codex review, mock host, embedded assets and vendor code |
| `scenes/` | Scene contract. User projects and `output/` stay out of Git by default |

See the [development guide](docs/development.md) for build and test instructions. Edit `web/panel/` and refresh to iterate on the UI. With the standalone server running, visit `http://127.0.0.1:8770/dev/host` for the mock host.

---

## Current Limitations (`v0.0.1`)

- **Blender worker language**: Scripts executing inside Blender remain Python (required by Blender's `bpy` API) using Blender's bundled interpreter.
- **Whitebox proxy scope**: Proxy export covers final evaluated mesh geometry only; volumes (e.g., steam), particles, and animated deformations are omitted in the whitebox and visible in Cycles renders.
- **Staging constraints**: Object staging supports tabletop translation, vertical lift, Z-axis rotation, and uniform scaling (no arbitrary 3-axis tilt); split/merge follows pre-declared `parts` in `panel.json`.
- **Lighting & motion constraints**: Light rig rotation orbits the rig as a group rather than per-lamp placement; camera motion uses 4 named easing curves without custom Bezier spline editing, in-place pan-only rotation, or mid-path segment insertion.
- **Session persistence**: Per-scene unsaved tuning drafts and Codex waiting queues live in service memory and reset on server restart; saved handoffs (`output/handoff/`) and finals (`output/final/`) persist on disk.
- **Bundle payload size**: Embedded panel HTML (including Three.js r128) is ~640 KB and typical whitebox mesh payloads are ~300 KB; host iframe size limits vary by MCP client.

---

## License

Licensed under the [Apache License 2.0](LICENSE).

Bundled Three.js r128 is distributed under the [MIT license](web/vendor/three.LICENSE.txt).
