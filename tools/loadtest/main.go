// Command loadtest 是一个多玩家模拟压测工具。
//
// 它模拟多个 WebSocket 客户端同时连接游戏服务器，
// 执行移动、攻击等基本操作，并输出延迟和吞吐量统计。
//
// 使用方式：
//
//	go run ./tools/loadtest -addr ws://localhost:8080/ws -players 50 -duration 30s
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QTTQ/nano-master/transport"
)

var (
	addr     = flag.String("addr", "ws://localhost:8080/ws", "游戏服务器 WebSocket 地址")
	players  = flag.Int("players", 10, "模拟玩家数量")
	duration = flag.Duration("duration", 30*time.Second, "测试持续时间")
	rate     = flag.Duration("rate", 100*time.Millisecond, "每个玩家的操作间隔")
)

type stats struct {
	connected    atomic.Int64
	disconnected atomic.Int64
	actionsSent  atomic.Int64
	actionsRcvd  atomic.Int64
	latencyTotal atomic.Int64
	latencyCount atomic.Int64
	errors       atomic.Int64
}

func (s *stats) avgLatency() time.Duration {
	count := s.latencyCount.Load()
	if count == 0 {
		return 0
	}
	return time.Duration(s.latencyTotal.Load() / count)
}

func main() {
	flag.Parse()

	fmt.Printf("压测参数:\n")
	fmt.Printf("  服务器地址: %s\n", *addr)
	fmt.Printf("  模拟玩家数: %d\n", *players)
	fmt.Printf("  测试时长:   %s\n", *duration)
	fmt.Printf("  操作间隔:   %s\n\n", *rate)

	var s stats
	ctx, cancel := context.WithTimeout(context.Background(), *duration+5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	start := time.Now()

	for i := 0; i < *players; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			runPlayer(ctx, id, *addr, *rate, &s)
		}(i)
	}

	// 实时统计输出
	ticker := time.NewTicker(5 * time.Second)
	go func() {
		for range ticker.C {
			elapsed := time.Since(start).Seconds()
			connected := s.connected.Load()
			actions := s.actionsSent.Load()
			fmt.Printf("[%4.0fs] 在线=%d 发送=%d 接收=%d 延迟=%v 错误=%d\n",
				elapsed, connected, actions, s.actionsRcvd.Load(), s.avgLatency(), s.errors.Load())
		}
	}()

	wg.Wait()
	ticker.Stop()

	elapsed := time.Since(start)
	fmt.Printf("\n压测完成:\n")
	fmt.Printf("  耗时:       %v\n", elapsed)
	fmt.Printf("  最大在线:   %d\n", s.connected.Load())
	fmt.Printf("  操作发送:   %d\n", s.actionsSent.Load())
	fmt.Printf("  操作接收:   %d\n", s.actionsRcvd.Load())
	fmt.Printf("  平均延迟:   %v\n", s.avgLatency())
	fmt.Printf("  错误数:     %d\n", s.errors.Load())

	if s.actionsSent.Load() > 0 {
		fmt.Printf("  吞吐量:     %.0f ops/s\n", float64(s.actionsSent.Load())/elapsed.Seconds())
	}
}

func runPlayer(ctx context.Context, id int, serverAddr string, interval time.Duration, s *stats) {
	u, err := url.Parse(serverAddr)
	if err != nil {
		log.Printf("[player-%d] parse addr: %v", id, err)
		return
	}
	u.RawQuery = fmt.Sprintf("token=p_loadtest_%d", id)

	conn, _, err := transport.Dial(ctx, u.String(), nil)
	if err != nil {
		log.Printf("[player-%d] connect: %v", id, err)
		s.errors.Add(1)
		return
	}
	defer conn.CloseNow()

	s.connected.Add(1)
	defer s.disconnected.Add(1)

	// 接收消息协程
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			s.actionsRcvd.Add(1)
			// 计算延迟：从消息中提取时间戳
			_ = msg // 消息内容用于调试，此处只计数
		}
	}()

	// 发送操作
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		action := randomAction(id)
		sendStart := time.Now()
		err := conn.Write(ctx, transport.MessageText, action)
		if err != nil {
			s.errors.Add(1)
			return
		}
		s.actionsSent.Add(1)
		s.latencyTotal.Add(int64(time.Since(sendStart)))
		s.latencyCount.Add(1)
	}
}

func randomAction(id int) []byte {
	action := rand.Intn(3)
	switch action {
	case 0:
		// 移动
		return []byte(fmt.Sprintf(`{"type":"move","x":%.1f,"y":%.1f}`,
			1+rand.Float64()*48, 1+rand.Float64()*48))
	case 1:
		// 攻击
		return []byte(fmt.Sprintf(`{"type":"attack","targetId":"monster_%d"}`, rand.Intn(10)))
	case 2:
		// 技能
		return []byte(fmt.Sprintf(`{"type":"skill","skillId":"skill_%d","targetId":"monster_%d"}`,
			1+rand.Intn(4), rand.Intn(10)))
	default:
		return []byte(`{"type":"move","x":25,"y":25}`)
	}
}
