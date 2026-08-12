package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/QTTQ/nano-master"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	// 创建框架 Scene，50ms tick（20 tick/s）
	scene := nano.NewScene("game", 50*time.Millisecond)

	// 启动场景 Tick 循环
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		log.Fatalf("场景启动失败: %v", err)
	}

	// 创建游戏服务器（封装 scene + 游戏特有数据）
	srv := NewGameServer(scene)

	// 事件分发 goroutine：每 tick 派发一次广播事件
	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		for range ticker.C {
			srv.dispatchEvents()
		}
	}()

	addr := ":8081"
	fmt.Printf("游戏服务器启动于 http://localhost%s\n", addr)
	fmt.Printf("打开浏览器访问 http://localhost%s\n", addr)
	log.Fatal(http.ListenAndServe(addr, srv))
}