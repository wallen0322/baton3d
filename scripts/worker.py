"""常驻的 Blender 工作进程：启动一次，之后每次“点渲染”只花渲染本身的时间。

    blender -b --factory-startup --python scripts/worker.py

从标准输入逐行读 JSON 指令，把结果打印到标准输出（带固定前缀，方便从 Blender 自己的日志里挑出来）。
所以它既能在本机当子进程跑，也能隔着一条不断开的 SSH 连接跑。输入流一关，进程自己退出。

指令：
    {"cmd": "open", "blend": "scenes/<id>/scene.blend", "frame": 1, "things": [...]}
    {"cmd": "probe", "paths": [...]}                读回属性当前值，用来检查面板里的路径有没有写错
    {"cmd": "scene"}                                成品的机位、可摆放的东西、灯的位置，外加一份给网页白模用的简化网格
    {"cmd": "render", "values": {路径: 值}, "stage": {...}, "scale": 0.5, "samples": 24, "crop": [x, y, w, h] 或 null}
    {"cmd": "frames", "values": {...}, "stage": {...}, "poses": [机位, ...], "scale": 0.25, "samples": 12}   运镜小样
    {"cmd": "pick", "stage": {...}, "x": 0.5, "y": 0.5}    画面上这一点对着场景里的什么、落在台面哪里
    {"cmd": "save", "values": {...}, "stage": {...}, "poses": [...], "out": "output/handoff/xxx/scene_user.blend"}
    {"cmd": "quit"}
每条指令可以带 "id"，回复里原样带回。

状态永远是“成品 + 这一次给的全部参数”：每条指令先把物体、灯、镜头恢复成打开工程时的样子，再应用参数，
所以不会有上一次操作的残留。
"""
import base64
import json
import math
import os
import struct
import sys
import time

import bpy
from mathutils import Matrix, Vector

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import bridge_common as bc  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
if "--" in sys.argv:
    args = sys.argv[sys.argv.index("--") + 1:]
    if len(args) == 2 and args[0] == "--workspace":
        ROOT = os.path.abspath(args[1])
TMP = os.path.join(ROOT, "output", "tmp")
MARK = "@@BRIDGE@@"
PROXY_TRIS = 2500      # 白模里每个物体最多保留的三角面数
BASE = {}              # 打开工程时记下的“成品”状态


def reply(obj):
    sys.stdout.write("\n" + MARK + json.dumps(obj) + "\n")
    sys.stdout.flush()


def vec(v):
    return [round(float(x), 5) for x in v]


# ---------- 成品状态的记录与恢复 ----------

def world_bounds(objects):
    """按算完修改器之后的真实几何求包围盒。曲线和文字自带的包围盒不可靠，所以一律转成网格再量。"""
    dg = bpy.context.evaluated_depsgraph_get()
    lo, hi = Vector((1e9, 1e9, 1e9)), Vector((-1e9, -1e9, -1e9))
    for o in objects:
        ev = o.evaluated_get(dg)
        try:
            mesh = ev.to_mesh()
        except RuntimeError:
            continue
        for v in mesh.vertices:
            p = o.matrix_world @ v.co
            lo = Vector(map(min, lo, p))
            hi = Vector(map(max, hi, p))
        ev.to_mesh_clear()
    return lo, hi


def remember_base(scene, things):
    dg = bpy.context.evaluated_depsgraph_get()
    cam = scene.camera
    mw = cam.evaluated_get(dg).matrix_world.copy()      # 父级、约束、动画都算进去之后的机位
    pos = mw.translation.copy()
    forward = -(mw.to_3x3() @ Vector((0.0, 0.0, 1.0))).normalized()
    dof = cam.data.dof
    if dof.focus_object is not None:
        dist = (dof.focus_object.evaluated_get(dg).matrix_world.translation - pos).dot(forward)
    elif dof.use_dof:
        dist = dof.focus_distance
    else:                                               # 没设对焦：取镜头正前方离场景里的东西最近的那一点
        names = [n for t in things or [] for n in t["objects"] if n in bpy.data.objects]
        lo, hi = world_bounds([bpy.data.objects[n] for n in names]) if names else (Vector((0, 0, 0)), Vector((0, 0, 0)))
        dist = ((lo + hi) / 2 - pos).dot(forward)
    dist = max(dist, 0.05)

    free_cam = bpy.data.objects.get("BridgeCam")        # 用户摆机位时用的镜头：没有父级和约束，直接给位置
    if free_cam is None:
        free_cam = bpy.data.objects.new("BridgeCam", cam.data)
        scene.collection.objects.link(free_cam)
    free_cam.animation_data_clear()

    BASE.clear()
    BASE.update(
        scene_camera=cam, free_camera=free_cam, lens=cam.data.lens,
        focus_object=dof.focus_object, focus_distance=dof.focus_distance,
        camera={"pos": vec(pos), "target": vec(pos + forward * dist), "lens": round(cam.data.lens, 3)},
        objects={}, things={}, frame=scene.frame_current,
    )
    for o in scene.objects:
        if o.parent is None and o.type in ("MESH", "CURVE", "FONT", "SURFACE", "META", "LIGHT"):
            BASE["objects"][o.name] = (o.matrix_world.copy(), o.hide_render)
    for t in things or []:
        objs = [bpy.data.objects[n] for n in t["objects"] if n in bpy.data.objects]
        if not objs:
            continue
        lo, hi = world_bounds(objs)
        BASE["things"][t["id"]] = {
            "label": t.get("label", t["id"]), "objects": [o.name for o in objs], "parent": t.get("parent"),
            "pivot": Vector(((lo.x + hi.x) / 2, (lo.y + hi.y) / 2, lo.z)), "size": vec(hi - lo),
        }


def look_at(pos, target):
    pos, target = Vector(pos), Vector(target)
    rot = (target - pos).normalized().to_track_quat("-Z", "Y")
    return Matrix.LocRotScale(pos, rot, None)


def set_camera(scene, pose):
    """pose 为 None 时回到成品的机位。"""
    data = BASE["scene_camera"].data
    if pose:
        cam = BASE["free_camera"]
        cam.matrix_world = look_at(pose["pos"], pose["target"])
        data.lens = float(pose.get("lens") or BASE["lens"])
        data.dof.focus_object = None
        data.dof.focus_distance = max((Vector(pose["target"]) - Vector(pose["pos"])).length, 0.05)
        scene.camera = cam
    else:
        data.lens = BASE["lens"]
        data.dof.focus_object = BASE["focus_object"]
        data.dof.focus_distance = BASE["focus_distance"]
        scene.camera = BASE["scene_camera"]


def about(pivot, turn_deg=0.0, scale=1.0, shift=(0.0, 0.0, 0.0)):
    """绕 pivot 这一点原地转、缩放，再平移（前后左右，以及上下）。"""
    to = Matrix.Translation(Vector((pivot.x + shift[0], pivot.y + shift[1], pivot.z + (shift[2] if len(shift) > 2 else 0.0))))
    return to @ Matrix.Rotation(math.radians(turn_deg), 4, "Z") @ Matrix.Scale(scale, 4) @ Matrix.Translation(-pivot)


def apply_all(scene, values=None, stage=None):
    stage = stage or {}
    for name, (matrix, hidden) in BASE["objects"].items():
        o = bpy.data.objects[name]
        o.matrix_world = matrix
        o.hide_render = hidden
    bc.apply_values(values or {})

    for tid, t in (stage.get("things") or {}).items():
        thing = BASE["things"].get(tid)
        if not thing or not t:
            continue
        m = about(thing["pivot"], t.get("turn", 0.0), max(0.05, float(t.get("scale", 1.0))), (t.get("dx", 0.0), t.get("dy", 0.0), t.get("dz", 0.0)))
        for name in thing["objects"]:
            o = bpy.data.objects[name]
            if name in BASE["objects"]:
                o.matrix_world = m @ BASE["objects"][name][0]
            if t.get("hidden"):
                for x in [o] + list(o.children_recursive):
                    x.hide_render = True

    turn = float(stage.get("light_turn") or 0.0)
    if abs(turn) > 1e-3:
        centre = Vector(BASE["camera"]["target"])
        m = about(Vector((centre.x, centre.y, 0.0)), turn)
        for name, (matrix, _) in BASE["objects"].items():
            if bpy.data.objects[name].type == "LIGHT":
                bpy.data.objects[name].matrix_world = m @ matrix

    set_camera(scene, stage.get("camera"))


def owners():
    """每个物体属于哪样东西、哪个可拆出来的部分。返回 (物体名 -> 东西, 物体名 -> 部分)。"""
    whole = {name: tid for tid, t in BASE["things"].items() if not t.get("parent") for name in t["objects"]}
    part = {name: tid for tid, t in BASE["things"].items() if t.get("parent") for name in t["objects"]}
    return whole, part


# ---------- 给网页白模用的简化网格 ----------

def surface_colour(obj):
    for slot in obj.material_slots:
        mat = slot.material
        if not mat or not mat.node_tree:
            continue
        node = mat.node_tree.nodes.get("P_BaseColor")
        if node is not None:
            return vec(node.outputs[0].default_value[:3])
        for n in mat.node_tree.nodes:
            if n.type == "BSDF_PRINCIPLED":
                return vec(n.inputs["Base Color"].default_value[:3])
    return [0.5, 0.5, 0.5]


def is_volume_only(obj):
    mats = [s.material for s in obj.material_slots if s.material and s.material.node_tree]
    if not mats:
        return False
    for mat in mats:
        out = next((n for n in mat.node_tree.nodes if n.type == "OUTPUT_MATERIAL"), None)
        if out is None or out.inputs["Surface"].is_linked:
            return False
    return True


def proxy_mesh(obj, dg):
    """取物体算完修改器之后的网格，面数太多就减面。返回世界坐标下的顶点和三角形。"""
    mesh = bpy.data.meshes.new_from_object(obj.evaluated_get(dg))
    tmp = bpy.data.objects.new("__proxy", mesh)
    bpy.context.scene.collection.objects.link(tmp)
    try:
        mesh.calc_loop_triangles()
        count = len(mesh.loop_triangles)
        if count > PROXY_TRIS:
            mod = tmp.modifiers.new("d", "DECIMATE")
            mod.ratio = PROXY_TRIS / count
            small = bpy.data.meshes.new_from_object(tmp.evaluated_get(bpy.context.evaluated_depsgraph_get()))
            tmp.modifiers.clear()
            tmp.data = small
            bpy.data.meshes.remove(mesh)
            mesh = small
            mesh.calc_loop_triangles()
        mw = obj.matrix_world
        verts = []
        for v in mesh.vertices:
            verts.extend(mw @ v.co)
        tris = []
        for t in mesh.loop_triangles:
            tris.extend(t.vertices)
        return verts, tris
    finally:
        bpy.data.objects.remove(tmp)
        bpy.data.meshes.remove(mesh)


def cmd_scene(msg):
    scene = bpy.context.scene
    apply_all(scene, msg.get("values"))   # 白模按当前参数取形状，摆放仍是成品的，用户的挪动由网页自己叠加
    bpy.context.view_layer.update()
    dg = bpy.context.evaluated_depsgraph_get()
    owner, part = owners()
    meshes, lights, ground = [], [], None
    for o in scene.objects:
        if o.type == "LIGHT":
            sx = o.data.size if o.data.type == "AREA" else 0.05
            sy = o.data.size_y if o.data.type == "AREA" and o.data.shape in ("RECTANGLE", "ELLIPSE") else sx
            corners = [vec(o.matrix_world @ Vector((x * sx / 2, y * sy / 2, 0.0))) for x, y in ((-1, -1), (1, -1), (1, 1), (-1, 1))]
            lights.append({"name": o.name, "corners": corners, "pos": vec(o.matrix_world.translation)})
            continue
        if o.type not in ("MESH", "CURVE", "FONT", "SURFACE", "META") or o.hide_render:
            continue
        lo, hi = world_bounds([o])
        if min(hi.x - lo.x, hi.y - lo.y) > 2.0:          # 两个方向都很大的平面当作台面，网页里画一块地面就行
            ground = {"z": round(hi.z, 5), "colour": surface_colour(o)}
            continue
        if is_volume_only(o):                            # 热气这类体积不进白模
            continue
        root = o
        while root.parent is not None:
            root = root.parent
        verts, tris = proxy_mesh(o, dg)
        if not tris:
            continue
        meshes.append({
            "name": o.name, "thing": owner.get(root.name), "part": part.get(root.name), "colour": surface_colour(o),
            "v": base64.b64encode(struct.pack("<%df" % len(verts), *verts)).decode("ascii"),
            "i": base64.b64encode(struct.pack("<%dI" % len(tris), *tris)).decode("ascii"),
        })
    r = scene.render
    cam = BASE["scene_camera"].data
    return {
        "camera": BASE["camera"], "sensor": cam.sensor_width, "aspect": r.resolution_x / r.resolution_y,
        "fps": r.fps, "ground": ground or {"z": 0.0, "colour": [0.3, 0.3, 0.3]},
        "things": [{"id": tid, "label": t["label"], "pivot": vec(t["pivot"]), "size": t["size"], "parent": t.get("parent")}
                   for tid, t in BASE["things"].items()],
        "meshes": meshes, "lights": lights,
    }


# ---------- 其他指令 ----------

def cmd_open(msg):
    root = os.path.realpath(ROOT)
    project = os.path.realpath(os.path.join(root, msg["blend"]))
    if not project.lower().endswith(".blend") or os.path.commonpath([root, project]) != root:
        raise ValueError("工程必须位于当前工作目录内")
    bpy.ops.wm.open_mainfile(filepath=project, use_scripts=False)
    bpy.context.preferences.filepaths.save_version = 0
    scene = bpy.context.scene
    if "frame" in msg:
        scene.frame_set(msg["frame"])
    info = bc.setup_cycles(scene, msg.get("samples", 24))
    scene.render.resolution_x, scene.render.resolution_y = bc.FINAL_RES
    bpy.context.view_layer.update()
    remember_base(scene, msg.get("things"))
    return {"render": info, "blender": bpy.app.version_string,
            "resolution": list(bc.FINAL_RES), "frame": scene.frame_current}


def cmd_probe(msg):
    values, errors = {}, {}
    for path in msg["paths"]:
        try:
            values[path] = bc.get_by_path(path)
        except Exception as exc:  # 路径写错、属性不存在
            errors[path] = repr(exc)
    return {"values": values, "errors": errors}


def render_jpeg(scene, samples, scale=None, crop=None, quality=90):
    scene.cycles.samples = int(samples)
    scene.render.resolution_percentage = 100 if crop else max(1, round(float(scale or 0.5) * 100))
    bc.set_crop(scene, crop)
    img = scene.render.image_settings
    img.file_format = "JPEG"
    img.quality = quality
    path = os.path.join(TMP, "preview_%d.jpg" % os.getpid())   # 带进程号：同一台渲染机上开两个工作进程也不会互相覆盖
    seconds = bc.render_to(scene, path)
    with open(path, "rb") as f:
        return seconds, f.read()


def cmd_render(msg):
    scene = bpy.context.scene
    t0 = time.time()
    apply_all(scene, msg.get("values"), msg.get("stage"))
    seconds, data = render_jpeg(scene, msg.get("samples", 24), msg.get("scale", 0.5), msg.get("crop"))
    return {"render_seconds": seconds, "worker_seconds": round(time.time() - t0, 3),
            "bytes": len(data), "image_b64": base64.b64encode(data).decode("ascii")}


def cmd_frames(msg):
    """运镜小样：同一组参数，镜头依次放到每个机位上各出一张小图。"""
    scene = bpy.context.scene
    t0 = time.time()
    stage = dict(msg.get("stage") or {})
    frames = []
    for pose in msg["poses"]:
        stage["camera"] = pose
        apply_all(scene, msg.get("values"), stage)
        _, data = render_jpeg(scene, msg.get("samples", 12), msg.get("scale", 0.25), None, quality=80)
        frames.append(base64.b64encode(data).decode("ascii"))
    return {"frames": frames, "worker_seconds": round(time.time() - t0, 3)}


def cmd_pick(msg):
    scene = bpy.context.scene
    apply_all(scene, None, msg.get("stage"))
    hidden = [o for o in scene.objects if o.type == "MESH" and (is_volume_only(o) or o.hide_render) and not o.hide_viewport]
    for o in hidden:                                   # 体积和已经隐藏的东西不挡点选
        o.hide_viewport = True
    try:
        bpy.context.view_layer.update()
        dg = bpy.context.evaluated_depsgraph_get()
        cam = scene.camera.evaluated_get(dg)
        frame = [cam.matrix_world @ c for c in cam.data.view_frame(scene=scene)]   # 右上、右下、左下、左上
        top = frame[3].lerp(frame[0], msg["x"])
        bottom = frame[2].lerp(frame[1], msg["x"])
        origin = cam.matrix_world.translation
        direction = (top.lerp(bottom, msg["y"]) - origin).normalized()
        hit, point, _normal, _index, obj, _matrix = scene.ray_cast(dg, origin, direction)
    finally:
        for o in hidden:
            o.hide_viewport = False
    out = {"hit": bool(hit), "object": None, "thing": None, "part": None, "point": None}
    if hit:
        root = obj.original
        while root.parent is not None:
            root = root.parent
        owner, part = owners()
        out.update(object=obj.original.name, thing=owner.get(root.name), part=part.get(root.name), point=vec(point))
    return out


def cmd_save(msg):
    scene = bpy.context.scene
    apply_all(scene, msg.get("values"), msg.get("stage"))
    poses = msg.get("poses") or []
    cam, old_range = BASE["free_camera"], (scene.frame_start, scene.frame_end)
    if poses:                                          # 运镜烤成关键帧，打开工程直接能播
        scene.camera = cam
        scene.frame_start, scene.frame_end = 1, len(poses)
        for i, pose in enumerate(poses, 1):
            cam.matrix_world = look_at(pose["pos"], pose["target"])
            cam.keyframe_insert("location", frame=i)
            cam.keyframe_insert("rotation_euler", frame=i)
    out = os.path.join(ROOT, msg["out"])
    os.makedirs(os.path.dirname(out), exist_ok=True)
    bpy.ops.wm.save_as_mainfile(filepath=out, copy=True)  # 另存副本，不动原工程
    if poses:
        cam.animation_data_clear()
        scene.frame_start, scene.frame_end = old_range
        scene.frame_set(BASE["frame"])
    return {"saved": msg["out"]}


def _b64(path):
    with open(path, "rb") as f:
        return base64.b64encode(f.read()).decode("ascii")


def cmd_final(msg):
    """按成品规格出一张，存到渲染机上的 out（.png 或 .jpg）。不走预览的那套缩放：宽高直接给，保证是偶数，后面好压视频。
    view_height：另外回传一张不高于这个高度的 JPEG，给面板显示用；want_file：把文件本身也传回去。"""
    scene = bpy.context.scene
    r = scene.render
    t0 = time.time()
    apply_all(scene, msg.get("values"), msg.get("stage"))
    out = os.path.join(ROOT, msg["out"])
    os.makedirs(os.path.dirname(out), exist_ok=True)
    old = (r.resolution_x, r.resolution_y, r.resolution_percentage)
    try:
        r.resolution_x, r.resolution_y, r.resolution_percentage = int(msg["width"]), int(msg["height"]), 100
        scene.cycles.samples = int(msg.get("samples", 128))
        bc.set_crop(scene, None)
        img = r.image_settings
        if out.lower().endswith(".png"):
            img.file_format, img.color_mode, img.compression = "PNG", "RGB", 30
        else:
            img.file_format, img.quality = "JPEG", 95
        seconds = bc.render_to(scene, out)
    finally:
        r.resolution_x, r.resolution_y, r.resolution_percentage = old
    result = {"render_seconds": seconds, "bytes": os.path.getsize(out)}
    limit = int(msg.get("view_height") or 0)
    if limit:
        view = os.path.join(TMP, "view_%d.jpg" % os.getpid())
        pic = bpy.data.images.load(out, check_existing=False)
        try:
            w, h = pic.size
            if h > limit:
                pic.scale(max(2, round(w * limit / h)), limit)
            pic.filepath_raw, pic.file_format = view, "JPEG"
            scene.render.image_settings.quality = 85
            pic.save()
        finally:
            bpy.data.images.remove(pic)
        result["view_b64"] = _b64(view)
    if msg.get("want_file"):
        result["file_b64"] = _b64(out)
    result["worker_seconds"] = round(time.time() - t0, 3)
    return result


def cmd_encode(msg):
    """把渲染机上的一串图压成 MP4（H.264）。用 Blender 自带的编码器，渲染机上不用另装软件。"""
    folder = os.path.join(ROOT, msg["frames"])
    names = sorted(f for f in os.listdir(folder) if f.lower().endswith((".jpg", ".png")))
    if len(names) < 2:
        raise ValueError("没有可以压成视频的画面")
    out = os.path.join(ROOT, msg["out"])
    first = bpy.data.images.load(os.path.join(folder, names[0]), check_existing=False)
    width, height = first.size
    bpy.data.images.remove(first)
    sc = bpy.data.scenes.new("bridge_encode")
    try:
        r = sc.render
        r.resolution_x, r.resolution_y, r.resolution_percentage = width, height, 100
        r.fps = int(msg.get("fps", 24))
        sc.frame_start, sc.frame_end = 1, len(names)
        ed = sc.sequence_editor_create()
        strips = ed.strips if hasattr(ed, "strips") else ed.sequences      # 5.0 起改叫 strips
        strip = strips.new_image("frames", os.path.join(folder, names[0]), 1, 1)
        for name in names[1:]:
            strip.elements.append(name)
        if hasattr(r.image_settings, "media_type"):
            r.image_settings.media_type = "VIDEO"
        r.image_settings.file_format = "FFMPEG"
        r.ffmpeg.format, r.ffmpeg.codec, r.ffmpeg.audio_codec = "MPEG4", "H264", "NONE"
        r.ffmpeg.constant_rate_factor = "HIGH"
        r.use_file_extension = False
        r.filepath = out
        sc.view_settings.view_transform = "Standard"                     # 画面已经是成品的颜色，不能再过一遍调色
        bpy.ops.render.render(animation=True, scene=sc.name)
    finally:
        bpy.data.scenes.remove(sc)
    result = {"frames": len(names), "bytes": os.path.getsize(out), "width": width, "height": height}
    if msg.get("want_file"):
        result["file_b64"] = _b64(out)
    return result


HANDLERS = {"open": cmd_open, "probe": cmd_probe, "scene": cmd_scene, "render": cmd_render,
            "frames": cmd_frames, "pick": cmd_pick, "save": cmd_save,
            "final": cmd_final, "encode": cmd_encode}


def main():
    os.makedirs(TMP, exist_ok=True)
    reply({"event": "ready", "blender": bpy.app.version_string})
    while True:
        line = sys.stdin.readline()
        if not line:  # 输入流关闭（服务退出或 SSH 断开），跟着退出
            break
        line = line.strip()
        if not line:
            continue
        msg = {}
        try:
            msg = json.loads(line)
            if msg.get("cmd") == "quit":
                break
            result = HANDLERS[msg["cmd"]](msg)
            result.update({"id": msg.get("id"), "ok": True})
            reply(result)
        except Exception as exc:
            reply({"id": msg.get("id"), "ok": False, "error": repr(exc)})


main()
