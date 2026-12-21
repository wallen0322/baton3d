// Package server coordinates scene state, rendering, browser requests and review sessions.
package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"baton3d/internal/blender"
	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

type M = jsonx.Object

var finalRes = [2]float64{1920, 1080}

var errNoSuchOp = errors.New("没有这个接口")

type callStat struct {
	count int
	last  time.Time
}

type App struct {
	root   string
	home   string
	where  string
	worker *blender.Worker
	// 跨多次 Blender 调用的交接期间，不能切走场景。等待用户时不持有这个锁。
	sceneLock sync.RWMutex
	checkMu   sync.Mutex

	mu         sync.Mutex
	panel      M
	base       M
	state      M // 面板当前状态，页面和模型读写的是同一份。存进来以后只整个换掉，不在原处改
	version    int
	sceneID    string
	sceneEpoch int
	kept       map[string]M        // 每个场景各自调到哪了，切走再切回来还在
	calls      map[string]callStat // 每个接口被调用的次数和最近时间，用来确认面板是否真的在用
	problems   []any
	checked    bool
	scene      M // 成品的机位、可摆放的东西、白模网格，第一次用到时向工作进程要
	sceneKey   string
	job        *finalJob
	jobSeq     int
	finals     []string // 没经过 AI、直接在面板里出过的成品，告诉模型一声
}

func New(root string, remote bool, scene string) (*App, error) {
	if scene == "" {
		scene = FirstScene(root)
	}
	return NewWorkspace(root, root, remote, scene)
}

// NewWorkspace keeps trusted runtime files separate from the user's scenes and outputs.
func NewWorkspace(root, home string, remote bool, scene string) (*App, error) {
	worker, where := blender.New(root, home, remote)
	a := &App{root: root, home: home, where: where, worker: worker, kept: map[string]M{}, calls: map[string]callStat{}}
	if scene == "" {
		return a, nil
	}
	return a, a.use(scene)
}

// listScenes：scenes/ 下每个带 panel.json 的文件夹是一个场景。
func listScenes(root string) []any {
	found := []any{}
	entries, _ := os.ReadDir(filepath.Join(root, "scenes"))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, "scenes", e.Name(), "panel.json"))
		if err != nil {
			continue
		}
		title := e.Name()
		if panel, err := jsonx.Decode(raw); err == nil && jsonx.String(jsonx.Map(panel)["title"]) != "" {
			title = jsonx.String(jsonx.Map(panel)["title"])
		}
		found = append(found, M{"id": e.Name(), "title": title})
	}
	return found
}

func (a *App) use(scene string) error {
	ids, known := []string{}, false
	for _, s := range listScenes(a.root) {
		id := jsonx.String(jsonx.Map(s)["id"])
		ids = append(ids, id)
		known = known || id == scene
	}
	if !known {
		return fmt.Errorf("没有这个场景：%s。可用的有：%s", scene, strings.Join(ids, "、"))
	}
	return a.usePanel(scene, filepath.Join("scenes", scene, "panel.json"))
}

func (a *App) usePanel(scene, panelPath string) error {
	a.sceneLock.Lock()
	defer a.sceneLock.Unlock()
	if a.sceneID == scene {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(a.root, panelPath))
	if err != nil {
		return err
	}
	loaded, err := tuning.DecodeOrdered(raw)
	if err != nil {
		return fmt.Errorf("%s 读不懂：%v", panelPath, err)
	}
	panel := jsonx.Map(loaded)
	blend := strings.ReplaceAll(jsonx.String(panel["blend"]), "\\", "/")
	if !filepath.IsLocal(blend) || strings.Contains(blend, ":") || !strings.EqualFold(filepath.Ext(blend), ".blend") {
		return fmt.Errorf("%s 的 blend 必须是工作目录内的相对 .blend 路径", panelPath)
	}
	panel["blend"] = blend

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil && a.job.status == "running" {
		return errors.New("正在出成品，等它出完或者先取消，再换场景。")
	}
	if a.sceneID != "" {
		a.kept[a.sceneID] = a.state
	}
	a.panel, a.sceneID = panel, scene
	a.sceneEpoch++
	a.base = tuning.DefaultState(panel)
	// 面板定义没变过才接着上次的
	if kept := a.kept[scene]; kept != nil && jsonx.SameKeys(kept, a.base) {
		a.state = kept
	} else {
		a.state = jsonx.Clone(a.base).(M)
	}
	a.version++
	a.problems, a.checked = []any{}, false
	a.scene, a.sceneKey = nil, ""
	return a.worker.Reopen(panel)
}

func (a *App) current() (panel, base, state M) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.panel, a.base, a.state
}

// FirstScene returns the first available scene ID, or an empty string in a fresh workspace.
func FirstScene(root string) string {
	if scenes := listScenes(root); len(scenes) > 0 {
		return jsonx.String(jsonx.Map(scenes[0])["id"])
	}
	return ""
}

func (a *App) Close()          { a.worker.Stop() }
func (a *App) Where() string   { return a.where }
func (a *App) WorkerStatus() M { return a.worker.Status() }
func (a *App) Problems() []any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]any(nil), a.problems...)
}
