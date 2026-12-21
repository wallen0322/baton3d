// Package blender manages a persistent local or SSH-connected Blender worker.
package blender

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

type M = jsonx.Object

const replyMark = "@@BRIDGE@@"

type blender struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	replies chan M
	gone    chan struct{} // 进程退出后关闭
}

func (b *blender) alive() bool {
	if b == nil {
		return false
	}
	select {
	case <-b.gone:
		return false
	default:
		return true
	}
}

type Worker struct {
	argv []string

	mu    sync.Mutex // 一次只让 Blender 做一件事
	proc  *blender
	panel M
	seq   int

	tailMu sync.Mutex // 护着下面两项，拿着它的时候不做慢的事
	tail   []string   // 工作进程最近的普通输出，出错时拿来诊断
	info   M          // 渲染设备、Blender 版本等，打开工程时得到
}

func (w *Worker) noteLine(line string) {
	w.tailMu.Lock()
	w.tail = append(w.tail, line)
	if len(w.tail) > 8 {
		w.tail = w.tail[len(w.tail)-8:]
	}
	w.tailMu.Unlock()
}

func (w *Worker) lastLines() string {
	w.tailMu.Lock()
	defer w.tailMu.Unlock()
	return strings.Join(w.tail, "\n")
}

func (w *Worker) pump(b *blender, out io.ReadCloser) {
	reader := bufio.NewReaderSize(out, 1<<16)
	mark := []byte(replyMark)
	for {
		line, err := reader.ReadBytes('\n') // 一行可能很长（整张图的 base64），所以不设上限
		if i := bytes.Index(line, mark); i >= 0 {
			var reply M
			if json.Unmarshal(bytes.TrimSpace(line[i+len(mark):]), &reply) == nil && reply != nil {
				b.replies <- reply
			}
		} else if text := strings.TrimSpace(string(line)); text != "" {
			w.noteLine(strings.ToValidUTF8(text, "?"))
		}
		if err != nil {
			break
		}
	}
	out.Close()
	b.cmd.Wait()
	close(b.gone)
}

// send：发一条指令，等它的回复。调用前要拿着 w.mu。
func (w *Worker) send(msg M, timeout time.Duration) (M, error) {
	b := w.proc
	if _, err := b.stdin.Write(append(jsonx.ASCII(msg), '\n')); err != nil {
		return nil, errors.New("Blender 工作进程退出了")
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case reply := <-b.replies:
			if id, ok := jsonx.Number(reply["id"]); !ok || int(id) != msg["id"].(int) {
				continue
			}
			if !jsonx.Bool(reply["ok"]) {
				text := jsonx.String(reply["error"])
				if text == "" {
					text = "未知错误"
				}
				return nil, errors.New(text)
			}
			return reply, nil
		case <-b.gone:
			// 退出前说的最后一句可能正是这条的回复：进程退出时它的输出已经全部读完，都在队列里
			select {
			case reply := <-b.replies:
				if id, ok := jsonx.Number(reply["id"]); ok && int(id) == msg["id"].(int) && jsonx.Bool(reply["ok"]) {
					return reply, nil
				}
				continue
			default:
			}
			return nil, errors.New("Blender 工作进程退出了")
		case <-deadline.C:
			return nil, fmt.Errorf("Blender 工作进程 %.0f 秒没有回应", timeout.Seconds())
		}
	}
}

func (w *Worker) start() error {
	cmd := exec.Command(w.argv[0], w.argv[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	r, wr, err := os.Pipe() // 标准输出和错误输出并到一起读
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = wr, wr
	if err := cmd.Start(); err != nil {
		r.Close()
		wr.Close()
		return fmt.Errorf("启动不了 Blender（%s）：%v", w.argv[0], err)
	}
	wr.Close()
	b := &blender{cmd: cmd, stdin: stdin, replies: make(chan M, 64), gone: make(chan struct{})}
	w.proc = b
	go w.pump(b, r)

	fail := func() error {
		w.kill()
		return errors.New("Blender 工作进程没有正常启动（检查路径，或远程是否已推送脚本并生成工程）。最后的输出：\n" + w.lastLines())
	}
	select {
	case first := <-b.replies:
		if jsonx.String(first["event"]) != "ready" {
			return fail()
		}
	case <-b.gone:
		return fail()
	case <-time.After(90 * time.Second):
		return fail()
	}
	if err := w.open(); err != nil {
		w.kill()
		return err
	}
	return nil
}

func (w *Worker) open() error {
	w.seq++
	frame := any(1)
	if f, ok := w.panel["frame"]; ok {
		frame = f
	}
	opened, err := w.send(M{"cmd": "open", "id": w.seq, "blend": w.panel["blend"], "frame": frame, "things": tuning.AllThings(w.panel)}, 120*time.Second)
	if err != nil {
		return err
	}
	w.tailMu.Lock() // 不用 w.mu：出图时别人还要能读到这几项
	w.info = M{"render": opened["render"], "blender": opened["blender"], "resolution": opened["resolution"], "frame": opened["frame"]}
	w.tailMu.Unlock()
	return nil
}

// reopen：换一个场景。进程留着，只是打开另一个工程。
func (w *Worker) Reopen(panel M) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.panel = panel
	if w.proc.alive() {
		if err := w.open(); err != nil {
			w.kill()
			return err
		}
	}
	return nil
}

func (w *Worker) Call(msg M, timeout time.Duration) (M, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.proc.alive() {
		if err := w.start(); err != nil {
			return nil, err
		}
	}
	w.seq++
	out := M{"id": w.seq}
	for k, v := range msg {
		out[k] = v
	}
	return w.send(out, timeout)
}

func (w *Worker) Status() M {
	w.tailMu.Lock()
	defer w.tailMu.Unlock()
	out := M{}
	for k, v := range w.info {
		out[k] = v
	}
	return out
}

func (w *Worker) kill() {
	if w.proc != nil && w.proc.alive() {
		w.proc.cmd.Process.Kill()
		<-w.proc.gone
	}
}

// stop：请 Blender 自己退出，10 秒不走就结束它。
func (w *Worker) Stop() {
	b := w.proc
	if !b.alive() {
		return
	}
	b.stdin.Write([]byte(`{"cmd": "quit"}` + "\n"))
	b.stdin.Close()
	select {
	case <-b.gone:
	case <-time.After(10 * time.Second):
		b.cmd.Process.Kill()
	}
}

// workerArgv：怎么把 Blender 工作进程叫起来，以及它在哪。
func workerArgv(root, home string, remote bool) ([]string, string) {
	if remote {
		host := config.Env("win", "BATON3D_RENDER_HOST", "BRIDGE_RENDER_HOST")
		dir := strings.ReplaceAll(config.Env(config.DefaultRemoteDir, "BATON3D_REMOTE_DIR", "BRIDGE_REMOTE_DIR"), "/", `\`)
		exe := config.Env("C:/Program Files/Blender Foundation/Blender 5.3/blender.exe", "BATON3D_REMOTE_BLENDER", "BRIDGE_REMOTE_BLENDER")
		remoteCmd := fmt.Sprintf(`cd /d "%s" && "%s" -b --factory-startup --disable-autoexec --python scripts\worker.py`, dir, exe)
		return []string{"ssh", "-o", "BatchMode=yes", "-o", "ServerAliveInterval=30", host, remoteCmd}, "远程 " + host
	}
	exe := config.Env("", "BATON3D_BLENDER", "BRIDGE_BLENDER")
	if exe == "" {
		exe = "blender"
		for _, known := range []string{"/Applications/Blender.app/Contents/MacOS/Blender", `C:\Program Files\Blender Foundation\Blender 5.3\blender.exe`} {
			if _, err := os.Stat(known); err == nil {
				exe = known
				break
			}
		}
	}
	return []string{exe, "-b", "--factory-startup", "--disable-autoexec", "--python", filepath.Join(home, "scripts", "worker.py"), "--", "--workspace", root}, "本机"
}

func New(root, home string, remote bool) (*Worker, string) {
	argv, where := workerArgv(root, home, remote)
	return &Worker{argv: argv}, where
}
