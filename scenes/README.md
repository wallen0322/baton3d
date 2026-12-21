# Scene contract · 场景契约

[English](#english) · [简体中文](#简体中文)

## 简体中文

这里存放本机场景。Git 只跟踪这份说明。新场景用单独的文件夹，避免覆盖上一轮。

1. 在 `scenes/<id>/` 保存完整的 Blender 工程。使用场景相机、灯光和材质，确认工程能独立打开。把依赖资源打包或使用相对路径。
2. 在同一目录写入 `panel.json`。下面只演示格式，控件应根据实际工程设计。路径从工作目录解析，RNA 属性相对 `bpy.data`。控件默认值应与初版一致。
3. 传给工具的 `scene` 是文件夹名。Codex 先调用 `preview_scene` 显示初版，等待用户选择。如果用户明确要调参，可直接调用 `open_tuner`。Claude 和 Antigravity 使用 `open_tuner`。
4. 同一项目的下一版用新目录。交接内容和成品保存在本机 `output/`。已加载的场景在切换后会使之前的审阅链接失效。

## English

Only this guide is tracked. Save a complete project with an active camera under `scenes/<id>/`. Pack dependencies or keep their paths relative. Write `panel.json` alongside the project **after** saving it. Use the folder name for the MCP `scene` argument. Set `blend` relative to the workspace root and RNA paths relative to `bpy.data`. Match the defaults to the authored frame.

Use `preview_scene` for the first Codex review or `open_tuner` for explicit tuning. Embedded hosts use `open_tuner`. Give each revision its own folder. Switching scenes invalidates previous review links. Saved handoffs and exports remain under `output/`.

### Minimal panel · 最小面板

This JSON fragment assumes an active scene named `Scene` with zero exposure. Replace the ID and property paths to match your project.

```json
{
  "scene_id": "project",
  "title": "Project",
  "blend": "scenes/project/scene.blend",
  "frame": 1,
  "preview": { "scale": 0.5, "samples": 32 },
  "zoom": { "size": [480, 270], "samples": 48 },
  "things": [],
  "controls": [
    {
      "id": "exposure",
      "type": "slider",
      "tab": "光影",
      "group": "光影",
      "label": "明暗",
      "left": "暗一点",
      "right": "亮一点",
      "default": 50,
      "bind": [
        { "path": "scenes[\"Scene\"].view_settings.exposure", "from": -1, "to": 1 }
      ]
    }
  ]
}
```

| Field | Meaning | 用途 |
| --- | --- | --- |
| `slider` | Maps 0–100 onto one or more numeric or vector bindings. | 一个滑块可联动多个数值或向量属性。 |
| `choice` | Each option has an `id`, `label` and `set` map from RNA paths to values. | 选项的 `set` 按声明顺序写入属性。 |
| `swatches` | Adds a CSS `swatch` per option. A shared RGB/RGBA path enables custom color. | 色块的属性值使用线性颜色，自定义取色会自动转换。 |
| `text` | Binds a string using `path`, with an optional `max` length. | 绑定可编辑的文字。 |
| `request` | Offers suggested notes for the next AI pass. | 留给下一轮 AI 的建议，不参与渲染。 |
| `things` | Entries use `id`, `label`, `objects` and optional `parts`. Object names must match the file. | 声明可摆放物体及可拆分的部件。 |

The current worker uses 16:9 framing. The control categories are `质感`, `光影`, `镜头` and `布置`. Reserve `_stage` for stage state and the `codex-` prefix for local revision folders.
