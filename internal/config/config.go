// Package config resolves the runtime workspace and host settings.
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	Version          = "0.0.1"
	DefaultRemoteDir = "D:/blendercache/baton3d"
)

func hasScenes(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "scenes"))
	return err == nil && info.IsDir()
}

// FindRoot：场景、Blender 脚本和产出放在哪个文件夹。依次看：--dir、环境变量 BATON3D_DIR、当前文件夹、程序所在的文件夹。
func FindRoot(flagDir string) (string, error) {
	if flagDir != "" { // 明说了用哪个，就只认它
		if abs, err := filepath.Abs(flagDir); err == nil && hasScenes(abs) {
			return abs, nil
		}
		return "", fmt.Errorf("%s 里没有场景文件夹 scenes/", flagDir)
	}
	candidates := []string{Env("", "BATON3D_DIR", "BRIDGE_DIR")}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, cwd)
	}
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		candidates = append(candidates, filepath.Dir(exe))
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if abs, err := filepath.Abs(dir); err == nil && hasScenes(abs) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("找不到场景文件夹 scenes/。在放着它的文件夹里运行，或者用 --dir 指明")
}

func Env(fallback string, names ...string) string {
	for _, name := range names {
		if v := os.Getenv(name); v != "" {
			return v
		}
	}
	return fallback
}
