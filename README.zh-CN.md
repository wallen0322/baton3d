<div align="center">
  <img src="web/panel/logo.svg" alt="" width="76" height="76" />
  <h1>Baton3D · 三维指挥棒</h1>
  <p><strong>你挥棒定调，AI 与 Blender 负责演奏。</strong><br />连接 AI Agent 与 Blender 的轻量化三维可视化精调与意图交接工具。</p>
  <p><img src="https://img.shields.io/badge/version-0.0.1-f1b55f?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/Blender-4.x%20%2F%205.x-EA7600?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/MCP_Apps-ext--apps-7ccf9a?style=flat-square&labelColor=17181b" alt="" height="20" /> <img src="https://img.shields.io/badge/License-Apache_2.0-4c8bf5?style=flat-square&labelColor=17181b" alt="" height="20" /></p>
  <p><a href="README.md">English</a> · <strong>简体中文</strong></p>
</div>

---

## 项目简介

如今 AI 已经能够直接编写脚本生成完整的 Blender 三维场景，但对非三维专业用户而言，**精细化调整**始终卡在两个极端之间：

- 直接打开 Blender 面对的是成百上千个节点、灯光与渲染参数，上手门槛极高；
- 全靠自然语言让大模型反复改（“再通透一点”“主体往右挪一点”“光再暖一点”），不仅消耗大量 Token，而且极易跑偏。

**Baton3D（三维指挥棒）** 是夹在 AI 宿主与常驻无头 Blender 之间的轻量化单文件 Go 服务：

1. **AI 交付场景与面板契约**：交付 `.blend` 工程，以及一份声明式的 `scenes/<场景>/panel.json`，定义用户能看懂的质感/光影控件与可摆放物体。
2. **用户在面板里直观定调**：直接在画面上微调材质、颜色、灯位、取景、摆放、复合运镜和三维空间标记，点击渲染即刻由常驻 Blender 输出 Cycles GPU 真图预览（**微调全程 0 LLM Token**）。
3. **直接出成品，或将方向交回 AI**：满意时直接后台渲染 1080p/4K PNG 或 24 fps H.264 MP4；需要进一步深化（加道具、换造型、照参考图做材质）时，一键将调整方向与全套材料（`preview.jpg`、`state.json`、`scene_user.blend`、`feedback.md` 及参考图）交回对话，由 AI 统筹优化下一版。

```mermaid
flowchart LR
    Host["AI 宿主 / 浏览器<br/>Antigravity · Claude Desktop · Codex · Web"] <-->|"MCP Apps (stdio)<br/>或本机 HTTP"| Core["baton3d<br/>零依赖 Go 单文件<br/>内嵌面板 + RNA 映射引擎"]
    Core <-->|"JSON-lines 长连接<br/>本机或远程 SSH"| Blender["常驻 Blender 进程<br/>无头 Cycles GPU<br/>OptiX · Metal · CUDA · HIP"]
    Core -.->|"交接包 / 成品输出"| Output["output/<br/>handoff/ · final/ · refs/"]
```

---

## 与现有工具的区别

| 维度 | 传统 Blender MCP | 纯 Web Three.js 预览器 | **Baton3D（三维指挥棒）** |
| :--- | :--- | :--- | :--- |
| **控制方式** | 由模型反复调用底层 `bpy` 接口 | 固定浏览控件 | 场景作者声明语义化控件（`panel.json`）+ 通用三维舞台 |
| **预览真实度** | Cycles 真图，但每次改参数都要模型重写脚本 | 实时光栅预览，无法还原 Cycles 光影材质 | Cycles GPU 真图预览 + 与 Blender 镜头 `0 像素` 对齐的 Three.js 白模 |
| **调参开销** | 每次微调都要走模型推理 | 低，但与 Blender 工程割裂 | **调参全程 0 Token**，常驻热启动 Blender 亚秒级出图 |
| **回传语义** | 纯聊天文本 | 手动截图与口头描述 | 结构化方向差异 + 射线反查三维坐标标记 + `.blend` 快照 + 参考图 |
| **宿主形态** | 仅文本工具返回 | 外部网页标签页 | 原生 **MCP Apps** 内嵌（Antigravity / Claude Desktop）、**Codex** 会话等待流、独立 Web 端 |

---

## 核心功能

### 可视化精调面板
- **质感与自定义取色**：支持单滑块同时驱动多个 Blender RNA 属性；色块控件自动提供 sRGB 转线性空间的 `#rrggbb` 自定义取色器；支持挂载“材质参考图”交给 AI 下一版还原。
- **光影与灯位旋转**：支持场景级明暗/冷暖滑块，并在三维白模中提供可拖动的环形灯位控制器，整组灯光绕主体实时旋转。
- **镜头取景与远近/透视解耦**：在与 Blender 镜头完全对齐的 Three.js 白模里拖拽旋转、滚轮推拉、Shift 平移；**远近**与**透视感（焦段）**解耦调节——改变焦段时自动补偿机位距离（希区柯克式推拉变焦），保持主体画面占比不变。
- **白模直觉摆放与拆合**：无需额外建模，工作进程自动从 `.blend` 导出减面后的白模网格（单物体 `< 2,500` 三角面，耗时 `< 1 秒`）。点选物体即可在台面拖拽平移、旋转（`↻`）、缩放（`⤢`）、抬高（`↕`，带垂线与地面投影提示）、隐藏、复位，并支持按 `parts` 定义将组合道具**拆开单独摆放或一键合并**。
- **复合运镜编排**：多段首尾相接的连续运镜，每段可自由叠加多种动作（推近、拉远、左右环绕、升降、左右平移，支持叠加倍数），独立设置时长与节奏曲线；提供全程时间线拖拽、俯视轨迹雷达图（等时采样点）、8 fps Cycles 运镜小样以及 24 fps H.264 MP4 成品导出。
- **三维射线标记与参考图**：在真图上点击任意位置写批注，由 Blender 实时射线反查命中的物体名与世界坐标（米）；切换机位或移动物体后标记自动重新投影；支持选文件或直接粘贴图片作为局部参考图。
- **分级预览与一键直出成品**：内置 `480p`、`720p`、`1080p`、`4K` 及自定义分辨率/采样档位，并估算等待耗时；支持后台异步直接渲染 **1080p / 4K PNG 成品图（256 采样）** 与 **720p / 1080p 24 fps H.264 MP4 视频**（调用 Blender 内置编码器，无需额外安装 FFmpeg）。

### 跨平台与架构特性
- **零依赖 Go 单文件**：纯 Go 标准库构建，前端页面、`three.min.js`（r128，MIT）与 Codex 页面全部内嵌在单个二进制文件中。
- **无需本机安装 Python**：Blender 侧工作脚本（`scripts/worker.py`、`scripts/bridge_common.py`）直接运行在 Blender 自带 Python 环境中。
- **本机与远程 GPU 双模式**：支持 macOS（Metal）、Windows（OptiX/CUDA）、Linux 本地直连，也支持轻薄本通过单条常驻 SSH 管道驱动局域网高性能 GPU 渲染机（`--remote`）。
- **纯 RNA 路径安全绑定**：面板参数读写严格通过 `bpy.data.path_resolve` 解析，调参阶段不执行任意代码。

---

## 快速开始

### 方式一：直接交给你的 AI Agent 一键安装（推荐）

不用手动配环境，直接复制下面这段提示词发给 **Claude、Codex（GPT）或 Antigravity（Gemini）**：

```text
请帮我下载、编译并将 Baton3D（https://github.com/wallen0322/baton3d.git）接入到当前 AI 客户端：
1. 将仓库克隆到本地合适目录（如果当前目录已包含源码则直接使用），并保留仓库中的 `scripts/` 目录。
2. 检查本机是否已安装 Go 1.22+ 和 Blender 4.x/5.x；若 Blender 不在默认路径，配置好 `BATON3D_BLENDER` 环境变量。
3. 运行 `go test ./...` 并编译可执行文件（macOS/Linux 生成 `baton3d`，Windows 生成 `baton3d.exe`），验证 `baton3d version` 输出正常。
4. 自动识别当前宿主环境（Antigravity / Claude Desktop / Codex），按 README.zh-CN.md 的说明完成 MCP 接入配置（可执行文件与 `--dir` 均使用绝对路径）。
5. 接入完成后，按 `scenes/README.md` 的契约帮我生成一个简单的测试场景（在 `scenes/<id>/` 下放入 `.blend` 和配套 `panel.json`），并用 Baton3D 打开让我立刻体验调参。
```

> **日常起手提示词**：装好以后，做任何新三维场景都可以一句话开干：
> ```text
> 用 Blender 帮我做一个<你的创意描述>三维场景，按 scenes/README.md 契约在 scenes/<id>/ 下保存工程和 panel.json，然后用 Baton3D 打开面板让我精调质感、光影和机位。
> ```

---

### 方式二：手动编译运行

#### 环境要求
- **Go 1.22+**（源码编译）
- **Blender 4.x 或 5.x**（已在 Blender 5.3.1 Cycles GPU 环境验证）

#### 1. 编译

```bash
# macOS / Linux
go build -o baton3d .

# Windows (PowerShell)
go build -o baton3d.exe .
```

检查版本：

```bash
./baton3d version
# baton3d 0.0.1
```

#### 2. 本机独立模式运行

首次启动是空工作区。由 AI 创建场景，或参照[场景契约](scenes/README.md)把 `.blend` 工程和 `panel.json` 放到同一个 `scenes/<id>/` 目录。已启动的面板可以重新加载场景。运行时保留仓库中的 `scripts/` 目录，Blender 会使用其中的 Python 脚本。

```bash
# macOS / Linux
./baton3d

# Windows
.\baton3d.exe
```

在浏览器打开 **`http://127.0.0.1:8770/`** 即可使用。若 Blender 不在默认安装目录，可通过环境变量 `BATON3D_BLENDER` 指定。

#### 3. 远程 GPU 渲染机模式（SSH）

当 AI 客户端运行在轻薄本（如 Mac），而渲染任务交给配置好 SSH 别名 `win` 的远程 GPU 主机时：

```bash
# 推送脚本、场景配置与初始 .blend 工程到远程渲染机
./scripts/run_remote.sh push

# 启动本机面板服务，常驻 Blender 跑在远程主机上
./baton3d --remote
```

浏览器打开 **`http://127.0.0.1:8770/`**。可通过 `BATON3D_RENDER_HOST`、`BATON3D_REMOTE_DIR`、`BATON3D_REMOTE_BLENDER` 覆盖默认连接参数。

> **macOS 提示**：若桌面应用内嵌终端连接局域网渲染机时报错 `No route to host`，请在「系统设置 → 隐私与安全性 → 本地网络」为该应用授权，或改用系统自带的“终端”运行。

---

## 隐私与工作区

- 请只打开来源可信的工程。工作进程关闭了 Blender 脚本自动执行，并把主工程路径限制在工作区内。Blender 和工程引用的外部资源仍然使用本机权限。
- 本地网页只监听回环地址。审阅链接请勿转发。Codex 工作区模式下，浏览器负责调节和提交，创建审阅与接收交接由 MCP 进程完成。
- AI 宿主可能收到预览图、反馈、文件路径和交接信息。SSH 助手的 `push` 命令会复制脚本、整个场景目录和 `output/` 顶层的 `.blend` 文件，运行前请核对目标主机。
- 本仓库默认忽略用户场景和输出。使用其他 Git 工作区时，请单独检查该仓库的忽略规则。

## AI 宿主接入

`baton3d mcp` 使用标准输入输出。默认模式优先连接版本和工作目录一致的本机服务，未启动服务时会按需加载 Blender。下文的 Codex 配置为每个进程独立管理浏览器连接。

### Antigravity（原生侧边栏 MCP App）

`open_tuner` 已声明 `com.google.antigravity/ui`（`aux_pane`，`hideFloatingComposer: true`），可在 Antigravity 侧边栏直接展开调节面板，通过 `ui/message` 实现零复制粘贴一键交接，并通过 `ui/update-model-context` 静默同步现状。

插件 `mcp_config.json` 示例：

```json
{
  "mcpServers": {
    "tuner": {
      "command": "/绝对路径/baton3d",
      "args": ["mcp", "--dir", "/绝对路径/baton3d工作目录"]
    }
  }
}
```

> Windows 下请在 `"command"` 中填写 `baton3d.exe` 的完整绝对路径。

### Claude Desktop（对话内嵌 MCP App）

在 Claude Desktop 的 MCP 配置（`claude_desktop_config.json`）中登记：

```json
{
  "mcpServers": {
    "baton3d": {
      "type": "stdio",
      "command": "/绝对路径/baton3d",
      "args": ["mcp", "--dir", "/绝对路径/baton3d工作目录"]
    }
  }
}
```

- 模型调用 `open_tuner`（可选 `scene` 参数切换场景）即可在对话中内嵌展示调节面板；
- 面板交互全部走仅面板可见的工具 `tuner_api`（`visibility: ["app"]`），不打断也不消耗模型轮次；
- 点击「调好了，按这个改」通过 `ui/message` 自动填入输入框，用户可按需补一句后回车发送；
- 模型也可通过 `get_tuner_state` 读取当前参数，或调用 `set_tuner_state` 替用户预设方向。

### Codex（会话隔离审阅与长轮询交接）

当 `baton3d mcp` 识别到客户端名称包含 `codex` 时，自动切换为 Codex 专用工具集（`preview_scene`、`open_tuner`、`wait_for_handoff`、`render_approved`、`get_tuner_state`、`set_tuner_state`），提供会话令牌隔离的独立审阅页（`/codex#<token>`）与调参页（`/codex/tune#<token>`）：

```powershell
# 在 Baton3D 安装目录运行一次。8771 已占用时为本轮分配可用的本机端口。
codex mcp add baton3d `
  --env BATON3D_SERVICE_URL=http://127.0.0.1:8771 `
  --env PYTHONDONTWRITEBYTECODE=1 `
  -- "$PWD\baton3d.exe" mcp --workspace --dir "$PWD"
```

`--workspace` 让场景和产出跟随 Codex 启动 MCP 时的工作目录。`--dir` 只指定程序资源和[面板规范](scenes/README.md)。独立会话各自等待交接，同一文件夹里的文件仍然共享。新工程请用新的场景 ID，想完全隔离时选一个空文件夹。首次调用预览时才启动本机页面，以工具返回的链接为准。

使用流程：
1. 调用 `preview_scene` 渲染 1080p 初版并返回本轮链接，页面提供「满意，直接出成品」「我自己调调」「让 AI 再改改」三个入口；
2. 紧接着调用 `wait_for_handoff` 挂起等待，不阻塞用户在浏览器内自由渲染预览，完整接收并确认回执后页面才会显示「Codex 已收到」；
3. 支持在同一页面连续修改并多次提交（通过 `--after <版本号>` 按序接收）。

以下命令供手动调试独立服务。先创建场景，再将 `project` 换成实际文件夹名。Codex 的自动模式无需这一步。

```bash
# 终端 1：启动常驻服务
./baton3d serve --port 8771

# 终端 2：开启审阅页 / 调参页并等待回传
./baton3d review --port 8771 --scene project
./baton3d tune   --port 8771 --scene project
./baton3d wait   --port 8771 --after 1 <session-id>
```

---

## 命令行与环境变量参考

### 子命令

```text
baton3d [serve] [--remote] [--port 8770] [--scene <场景id>] [--dir <工作目录>]
baton3d mcp     [--workspace] [--scene <场景id>] [--dir <工作目录>]
baton3d review  [--port 8771] [--scene <场景id>] [--dir <工作目录>]
baton3d tune    [--port 8771] [--scene <场景id>] [--dir <工作目录>]
baton3d wait    [--port 8771] [--after <版本号>] [--dir <工作目录>] <session>
baton3d version
```

### 环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `BATON3D_DIR` | 当前目录 / 程序目录 | 包含 `scenes/`、`scripts/`、`output/` 的工作目录 |
| `BATON3D_BLENDER` | 自动探测常见路径 | 本机 `blender` 可执行文件路径 |
| `BATON3D_REMOTE` | `0` | MCP 模式下设为 `1` 时，自启动工作进程走远程 SSH 渲染机 |
| `BATON3D_RENDER_HOST` | `win` | 远程渲染机的 SSH Host 别名 |
| `BATON3D_REMOTE_DIR` | `D:/blendercache/baton3d` | 远程渲染机上的工作目录 |
| `BATON3D_REMOTE_BLENDER` | Blender 5.3 默认路径 | 远程渲染机上的 Blender 可执行文件路径 |
| `BATON3D_SERVICE_URL` | `http://127.0.0.1:8770` | 共享服务地址。Codex 独立模式优先使用这里的端口 |

---

## 场景契约（`panel.json`）与交接产物

参阅[场景契约](scenes/README.md)，了解 `panel.json` 的字段、控件类型、属性绑定和最小配置。

### 交接包目录结构

交接包写入当前工作区的 `output/handoff/`。使用远程渲染机时，工程快照保存在渲染机的同一相对路径。

```text
output/handoff/<revision-id>/
├── preview.jpg        # 与提交参数完全一致的 Cycles 预览图
├── state.json         # 默认值、用户状态、变化摘要与解析后的 RNA 数值（status: direction_confirmed_not_final）
├── scene_user.blend   # 已应用全部参数与舞台摆放的工程快照
├── feedback.md        # 面向 AI 的第一人称方向交接文本
└── pin1_ref.jpg       # 可选：用户随标记附带的参考图副本
```

---

## 实测参考

测试环境：**Windows · NVIDIA RTX 5060 Ti · Blender 5.3.1（OptiX、OpenImageDenoise GPU 降噪、CPU 合成、Persistent Data）**，除特别注明外预览分辨率为 `960×540`：

| 项目 | 耗时 |
| :--- | :--- |
| 960×540 预览（32 采样，内部测试场景） | 0.2 – 0.8 秒 |
| 修改三维文字内容后出图 | 0.2 – 0.3 秒 |
| 画面点击射线反查坐标（标记落点） | 即时 |
| 自动导出白模网格（8 个物体，约 1.2 万三角面，309 KB） | 0.7 秒 |
| 切换场景 | 0.1 – 0.8 秒 |
| 分档预览耗时：480p / 720p / 1080p / 4K | 0.7 / 1.5 / 3.2 / 17.6 秒 |
| 运镜真图小样（32 帧，480×270，12 采样） | 12.9 秒 |
| 直接导出成品图（1080p，256 采样 PNG） | 约 11 秒 |
| 直接导出运镜视频（720p，48 帧，64 采样 MP4） | 约 86 秒（约 1.7 秒/帧） |
| 白模与 Blender 镜头投影对齐误差（6 采样点校验） | 0 像素 |

这些数据来自开发阶段的本机测试，实际耗时受分辨率、采样、材质复杂度和硬件影响。

---

## 目录结构与开发指南

| 路径 | 说明 |
| :--- | :--- |
| `main.go` · `internal/config/` | 命令行、安装路径与工作区配置 |
| `internal/mcp/` | MCP 协议、宿主工具与 Codex 等待交接 |
| `internal/server/` | HTTP、场景状态、预览、成品输出与会话队列 |
| `internal/tuning/` · `internal/jsonx/` | 面板控件映射、属性顺序与调整方向摘要 |
| `internal/blender/` · `scripts/` | 常驻 Blender、Python 工作脚本与 SSH 工具 |
| `web/` | 调参面板、Codex 审阅页、模拟宿主、内嵌资源与第三方库 |
| `scenes/` | 场景规范。用户工程和 `output/` 默认不进 Git |

测试与构建步骤见[开发指南](docs/development.md)。本地开发时，直接修改 `web/panel/` 后刷新页面即可。启动独立服务后，可在 `http://127.0.0.1:8770/dev/host` 查看模拟宿主。

---

## 当前版本限制（`v0.0.1`）

- **Blender 内部脚本**：受 Blender API 限制，`scripts/` 下在 Blender 进程内运行的脚本为 Python，复用 Blender 自带解释器，无需单独配置环境。
- **白模代理范围**：自动导出的白模仅包含网格几何体，不包含体积（如热气）、粒子和骨骼/形变动画，最终效果以 Cycles 真图为准。
- **摆放自由度**：支持台面平移、竖直抬高、绕 Z 轴旋转与整体缩放，暂不支持任意三轴倾斜；拆合仅按 `panel.json` 预定义的 `parts` 执行。
- **灯光与运镜边界**：灯位支持整组绕主体旋转，不支持单灯独立位移；运镜内置 4 种预设节奏曲线，暂不支持自定义贝塞尔曲线编辑、原地摇镜/变焦及段间插入。
- **状态持久化**：多场景切换草稿与 Codex 等待队列保存在服务内存中，重启后清空；已提交的交接包（`output/handoff/`）与成品（`output/final/`）持久保存在磁盘。
- **内嵌资源体积**：内嵌 Three.js r128 后的自包含面板约 640 KB，典型场景白模网格约 300 KB，具体上限受各 MCP 宿主限制。

---

## 开源协议

本项目基于 [Apache License 2.0](LICENSE) 开源。

内嵌的 Three.js r128 使用 [MIT 许可证](web/vendor/three.LICENSE.txt)。
