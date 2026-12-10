package idgen

import (
	"strings"
	"sync"
	"testing"
)

// TestNewNeverRepeatsWithinProcess 验证同一进程内任意次数的调用都不会产生重复 ID，
// 即使它们发生在同一个时钟粒度内。
func TestNewNeverRepeatsWithinProcess(t *testing.T) {
	const total = 100000
	seen := make(map[string]struct{}, total)
	for i := 0; i < total; i++ {
		id := New("comp")
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id %q at iteration %d", id, i)
		}
		seen[id] = struct{}{}
	}
}

// TestNewKeepsPrefix 验证生成结果保留调用方给的前缀，便于日志排查与仓储分表。
func TestNewKeepsPrefix(t *testing.T) {
	id := New("comp")
	if !strings.HasPrefix(id, "comp-") {
		t.Fatalf("id = %q, want prefix comp-", id)
	}
	if strings.HasPrefix(New(""), "-") {
		t.Fatal("empty prefix should not produce a leading separator")
	}
}

// TestNewIsSafeUnderConcurrency 验证并发调用下同样不会重复。
func TestNewIsSafeUnderConcurrency(t *testing.T) {
	const workers = 16
	const perWorker = 2000

	var mu sync.Mutex
	seen := make(map[string]struct{}, workers*perWorker)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]string, 0, perWorker)
			for i := 0; i < perWorker; i++ {
				local = append(local, New("comp"))
			}
			mu.Lock()
			defer mu.Unlock()
			for _, id := range local {
				if _, dup := seen[id]; dup {
					t.Errorf("duplicate id %q under concurrency", id)
					return
				}
				seen[id] = struct{}{}
			}
		}()
	}
	wg.Wait()
}
