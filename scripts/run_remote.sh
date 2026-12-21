#!/usr/bin/env bash
# 和远程渲染机之间搬东西、在上面跑 Blender。本机直接渲染时不需要这个脚本。
#
#   ./scripts/run_remote.sh push                      推送 scripts/、scenes/ 和本机已有的 output/*.blend
#   ./scripts/run_remote.sh blender <Blender 参数>    在远程任务目录里执行 blender -b --factory-startup ...
#   ./scripts/run_remote.sh pull                      把远程 output/ 拉回本机
#   ./scripts/run_remote.sh clean                     清空远程 output/（工程、成品、交接材料都会删掉）
#
# 三个环境变量可覆盖默认值：BATON3D_RENDER_HOST、BATON3D_REMOTE_DIR、BATON3D_REMOTE_BLENDER。
set -euo pipefail

HOST="${BATON3D_RENDER_HOST:-${BRIDGE_RENDER_HOST:-win}}"
REMOTE_DIR="${BATON3D_REMOTE_DIR:-${BRIDGE_REMOTE_DIR:-D:/blendercache/baton3d}}"
REMOTE_BLENDER="${BATON3D_REMOTE_BLENDER:-${BRIDGE_REMOTE_BLENDER:-C:/Program Files/Blender Foundation/Blender 5.3/blender.exe}}"

HERE="$(cd "$(dirname "$0")/.." && pwd)"
REMOTE_DIR_WIN="${REMOTE_DIR//\//\\}"
SSH=(ssh -o BatchMode=yes "$HOST")

cmd="${1:-}"
shift || true
case "$cmd" in
  push)
    "${SSH[@]}" "if not exist \"$REMOTE_DIR_WIN\\output\" mkdir \"$REMOTE_DIR_WIN\\output\""
    scp -q -r "$HERE/scripts" "$HERE/scenes" "$HOST:$REMOTE_DIR/"
    if compgen -G "$HERE/output/*.blend" > /dev/null; then
      scp -q "$HERE"/output/*.blend "$HOST:$REMOTE_DIR/output/"
    fi
    echo "pushed to $HOST:$REMOTE_DIR"
    ;;
  blender)
    "${SSH[@]}" "cd /d \"$REMOTE_DIR_WIN\" && \"$REMOTE_BLENDER\" -b --factory-startup $*"
    ;;
  pull)
    mkdir -p "$HERE/output"
    scp -q -r "$HOST:$REMOTE_DIR/output" "$HERE/"
    echo "pulled into $HERE/output"
    ;;
  clean)
    "${SSH[@]}" "if exist \"$REMOTE_DIR_WIN\\output\" rmdir /s /q \"$REMOTE_DIR_WIN\\output\""
    "${SSH[@]}" "mkdir \"$REMOTE_DIR_WIN\\output\""
    ;;
  *)
    sed -n '2,9p' "$0"
    exit 1
    ;;
esac
