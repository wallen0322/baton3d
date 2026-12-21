// Command baton3d starts the local renderer or an MCP server over stdio.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/internal/mcp"
	"baton3d/internal/server"
)

func die(text string) {
	fmt.Fprintln(os.Stderr, text)
	os.Exit(1)
}

func main() {
	args, mode := os.Args[1:], "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		mode, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("baton3d", flag.ExitOnError)
	remote := flags.Bool("remote", false, "Blender 跑在远程渲染机上（经 SSH）")
	port := flags.Int("port", 8770, "本地服务的端口")
	after := flags.Int("after", 0, "同一页面上次已接收的版本号")
	scene := flags.String("scene", "", "启动时打开哪个场景（scenes/ 下的文件夹名）")
	dir := flags.String("dir", "", "场景、Blender 脚本和产出所在的文件夹")
	workspace := flags.Bool("workspace", false, "MCP 使用当前对话的工作目录，--dir 仅指定程序资源")
	flags.Parse(args)

	switch mode {
	case "version":
		fmt.Println("baton3d " + config.Version)
		return
	case "serve", "mcp", "review", "tune", "wait":
	default:
		die("不认识的用法：" + mode + "\n\n  baton3d [serve] [--remote] [--port 8770] [--scene 名字] [--dir 文件夹]\n  baton3d mcp [--workspace] [--scene 名字] [--dir 文件夹]\n  baton3d review|tune|wait [--port 8771] [--scene 名字] [--after 版本]\n  baton3d version")
	}
	root, err := config.FindRoot(*dir)
	if err != nil {
		die(err.Error())
	}
	if *workspace {
		if mode != "mcp" {
			die("--workspace 用于 mcp 模式")
		}
		cwd, err := os.Getwd()
		if err != nil {
			die(err.Error())
		}
		mcp.Run(cwd, root, *scene, true)
		return
	}
	if mode == "review" || mode == "tune" || mode == "wait" {
		if err := mcp.RunRound(root, mode, *port, *scene, flags.Arg(0), *after); err != nil {
			die(err.Error())
		}
		return
	}
	if *scene == "" {
		*scene = server.FirstScene(root)
	}
	if mode == "mcp" {
		mcp.Run(root, root, *scene, false)
		return
	}

	// 端口已被占用时先看是不是自己：服务已经在跑就不用再启动一份
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		endpoint := fmt.Sprintf("http://127.0.0.1:%d", *port)
		if err := server.CheckEndpoint(context.Background(), http.DefaultClient, endpoint, root); err == nil {
			fmt.Printf("Baton3D 已在运行。直接打开 %s/\n", endpoint)
			return
		}
		die(fmt.Sprintf("端口 %d 被别的程序占用了，换一个端口：baton3d --port %d", *port, *port+1))
	}

	app, err := server.New(root, *remote, *scene)
	if err != nil {
		die(err.Error())
	}
	if *scene != "" {
		fmt.Printf("正在启动常驻 Blender（%s）…\n", app.Where())
		t0 := time.Now()
		if err := app.CheckPanel(); err != nil {
			listener.Close()
			text := err.Error()
			if strings.Contains(text, "No route to host") || strings.Contains(text, "Operation not permitted") {
				text += "\n\n这个终端连不上局域网里的渲染机。在 macOS 上，这通常是当前这个终端所属的应用没有“本地网络”权限：" +
					"\n  系统设置 → 隐私与安全性 → 本地网络，给它打开；或者换到系统自带的“终端”里运行。" +
					"\n可以先用 ssh 单独连一次渲染机确认。"
			}
			die(text)
		}
		info := app.WorkerStatus()
		render := jsonx.Map(info["render"])
		device := "CPU"
		if gpus := jsonx.Array(render["gpu"]); len(gpus) > 0 {
			device = jsonx.String(gpus[0])
		}
		fmt.Printf("就绪，用时 %.1f 秒。%s %s，Blender %s\n", time.Since(t0).Seconds(), jsonx.String(render["backend"]), device, jsonx.String(info["blender"]))

		for _, p := range app.Problems() {
			fmt.Println("注意：" + jsonx.String(p))
		}

	} else {
		fmt.Printf("工作区已就绪。把第一个场景放进 %s 后刷新页面。\n", filepath.Join(root, "scenes"))
	}
	fmt.Printf("打开 http://127.0.0.1:%d/\n", *port)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		app.Close()
		os.Exit(0)
	}()
	httpServer := &http.Server{Handler: server.NewHandler(app, *port), ReadHeaderTimeout: 5 * time.Second}
	if err := httpServer.Serve(listener); err != nil {
		app.Close()
		die(err.Error())
	}
}
