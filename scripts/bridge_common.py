"""Blender worker helpers for Cycles settings, RNA properties and rendering."""
import time

import bpy

FINAL_RES = (1920, 1080)


def setup_cycles(scene, samples):
    """统一渲染设置。返回实际用到的设备说明，写进清单和实测报告。"""
    scene.render.engine = "CYCLES"
    prefs = bpy.context.preferences.addons["cycles"].preferences
    backend = "NONE"
    for candidate in ("OPTIX", "METAL", "CUDA", "HIP", "ONEAPI"):
        try:
            prefs.compute_device_type = candidate
            backend = candidate
            break
        except TypeError:
            continue
    prefs.get_devices()
    gpu_names = []
    for dev in prefs.devices:
        dev.use = dev.type == backend
        if dev.use:
            gpu_names.append(dev.name)
    cy = scene.cycles
    cy.device = "GPU" if gpu_names else "CPU"
    cy.samples = samples
    cy.use_adaptive_sampling = False
    cy.use_denoising = True
    try:
        cy.denoiser = "OPENIMAGEDENOISE"
    except TypeError:
        pass
    if hasattr(cy, "denoising_use_gpu"):
        cy.denoising_use_gpu = bool(gpu_names)
    scene.render.use_persistent_data = True
    if hasattr(scene.render, "compositor_device"):
        scene.render.compositor_device = "CPU"
    scene.view_settings.view_transform = "AgX"
    scene.render.image_settings.file_format = "PNG"
    scene.render.image_settings.color_mode = "RGB"
    return {
        "backend": backend,
        "device": cy.device,
        "gpu": gpu_names,
        "samples": samples,
        "denoiser": cy.denoiser if cy.use_denoising else "off",
        "denoise_on_gpu": bool(getattr(cy, "denoising_use_gpu", False)),
        "view_transform": scene.view_settings.view_transform,
        "persistent_data": True,
        "adaptive_sampling": False,
    }


def _split(path):
    parent, _, attr = path.rpartition(".")
    return bpy.data.path_resolve(parent), attr


def get_by_path(path):
    """读取属性。路径相对 bpy.data，只走 RNA 路径解析，不执行代码。"""
    owner, attr = _split(path)
    value = getattr(owner, attr)
    if isinstance(value, str):      # 三维文字的内容
        return value
    try:
        return [float(v) for v in value]
    except TypeError:
        return float(value)


def set_by_path(path, value):
    owner, attr = _split(path)
    setattr(owner, attr, value)


def apply_values(values):
    for path, value in values.items():
        set_by_path(path, value)


def set_crop(scene, crop):
    """crop = [x, y, w, h]，归一化，原点在左上角。传 None 关闭裁剪。"""
    r = scene.render
    if crop is None:
        r.use_border = False
        r.use_crop_to_border = False
        return
    x, y, w, h = crop
    r.use_border = True
    r.use_crop_to_border = True
    r.border_min_x = x
    r.border_max_x = x + w
    r.border_max_y = 1.0 - y
    r.border_min_y = 1.0 - (y + h)


def render_to(scene, filepath):
    """渲染一张并返回耗时（秒）。"""
    scene.render.filepath = filepath
    t0 = time.time()
    bpy.ops.render.render(write_still=True)
    return round(time.time() - t0, 3)
