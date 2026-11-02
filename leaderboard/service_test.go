package leaderboard

import (
	"testing"
)

func TestRegisterBoard(t *testing.T) {
	s := New()
	err := s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true})
	if err != nil {
		t.Fatalf("RegisterBoard failed: %v", err)
	}
}

func TestRegisterBoardEmptyID(t *testing.T) {
	s := New()
	err := s.RegisterBoard(Board{ID: ""})
	if err != ErrBoardIDRequired {
		t.Fatalf("expected ErrBoardIDRequired, got %v", err)
	}
}

func TestSetScore(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	entry, err := s.SetScore("level", "player1", 100)
	if err != nil {
		t.Fatalf("SetScore failed: %v", err)
	}
	if entry.Score != 100 {
		t.Fatalf("expected score 100, got %d", entry.Score)
	}
	if entry.Rank != 1 {
		t.Fatalf("expected rank 1, got %d", entry.Rank)
	}
}

func TestSetScoreUpdate(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	_, _ = s.SetScore("level", "player1", 100)
	entry, err := s.SetScore("level", "player1", 200)
	if err != nil {
		t.Fatalf("SetScore update failed: %v", err)
	}
	if entry.Score != 200 {
		t.Fatalf("expected score 200, got %d", entry.Score)
	}
}

func TestSetScoreBoardNotFound(t *testing.T) {
	s := New()
	_, err := s.SetScore("nonexistent", "player1", 100)
	if err == nil {
		t.Fatal("expected error for nonexistent board")
	}
}

func TestSetScoreEmptyFields(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true})

	_, err := s.SetScore("", "player1", 100)
	if err != ErrBoardIDRequired {
		t.Fatalf("expected ErrBoardIDRequired, got %v", err)
	}

	_, err = s.SetScore("level", "", 100)
	if err != ErrPlayerIDRequired {
		t.Fatalf("expected ErrPlayerIDRequired, got %v", err)
	}
}

func TestRanking(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	_, _ = s.SetScore("level", "player1", 100)
	_, _ = s.SetScore("level", "player2", 200)
	_, _ = s.SetScore("level", "player3", 150)

	board, entries, err := s.GetBoard("level", 0)
	if err != nil {
		t.Fatalf("GetBoard failed: %v", err)
	}
	if board.ID != "level" {
		t.Fatalf("expected board ID 'level', got '%s'", board.ID)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	// 降序排列：player2(200) > player3(150) > player1(100)
	if entries[0].PlayerID != "player2" || entries[0].Rank != 1 {
		t.Fatalf("expected player2 rank 1, got %s rank %d", entries[0].PlayerID, entries[0].Rank)
	}
	if entries[1].PlayerID != "player3" || entries[1].Rank != 2 {
		t.Fatalf("expected player3 rank 2, got %s rank %d", entries[1].PlayerID, entries[1].Rank)
	}
	if entries[2].PlayerID != "player1" || entries[2].Rank != 3 {
		t.Fatalf("expected player1 rank 3, got %s rank %d", entries[2].PlayerID, entries[2].Rank)
	}
}

func TestRankingAscending(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "time", Name: "通关时间", Desc: false, Capacity: 10})

	_, _ = s.SetScore("time", "player1", 300)
	_, _ = s.SetScore("time", "player2", 100)
	_, _ = s.SetScore("time", "player3", 200)

	_, entries, err := s.GetBoard("time", 0)
	if err != nil {
		t.Fatalf("GetBoard failed: %v", err)
	}
	// 升序排列：player2(100) < player3(200) < player1(300)
	if entries[0].PlayerID != "player2" {
		t.Fatalf("expected player2 first, got %s", entries[0].PlayerID)
	}
	if entries[2].PlayerID != "player1" {
		t.Fatalf("expected player1 last, got %s", entries[2].PlayerID)
	}
}

func TestRankingCapacity(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 3})

	_, _ = s.SetScore("level", "player1", 100)
	_, _ = s.SetScore("level", "player2", 200)
	_, _ = s.SetScore("level", "player3", 150)
	_, _ = s.SetScore("level", "player4", 50)

	_, entries, err := s.GetBoard("level", 0)
	if err != nil {
		t.Fatalf("GetBoard failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (capacity 3), got %d", len(entries))
	}
}

func TestGetRank(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	_, _ = s.SetScore("level", "player1", 100)
	_, _ = s.SetScore("level", "player2", 200)
	_, _ = s.SetScore("level", "player3", 150)

	entry, err := s.GetRank("level", "player1")
	if err != nil {
		t.Fatalf("GetRank failed: %v", err)
	}
	if entry.Rank != 3 {
		t.Fatalf("expected player1 rank 3, got %d", entry.Rank)
	}

	_, err = s.GetRank("level", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent player")
	}
}

func TestRemovePlayer(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	_, _ = s.SetScore("level", "player1", 100)
	_, _ = s.SetScore("level", "player2", 200)
	_, _ = s.SetScore("level", "player3", 150)

	err := s.RemovePlayer("level", "player2")
	if err != nil {
		t.Fatalf("RemovePlayer failed: %v", err)
	}

	_, entries, _ := s.GetBoard("level", 0)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries after removal, got %d", len(entries))
	}

	// 移除后排名重新计算
	if entries[0].PlayerID != "player3" || entries[0].Rank != 1 {
		t.Fatalf("expected player3 rank 1, got %s rank %d", entries[0].PlayerID, entries[0].Rank)
	}
}

func TestRemovePlayerNotFound(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true})
	err := s.RemovePlayer("level", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent player")
	}
}

func TestResetBoard(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 10})

	_, _ = s.SetScore("level", "player1", 100)
	_, _ = s.SetScore("level", "player2", 200)

	err := s.ResetBoard("level")
	if err != nil {
		t.Fatalf("ResetBoard failed: %v", err)
	}

	_, entries, _ := s.GetBoard("level", 0)
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries after reset, got %d", len(entries))
	}
}

func TestAllowDup(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "kill", Name: "击杀排行", Desc: true, AllowDup: true, Capacity: 10})

	_, _ = s.SetScore("kill", "player1", 100)
	_, _ = s.SetScore("kill", "player1", 200)
	_, _ = s.SetScore("kill", "player2", 150)

	_, entries, _ := s.GetBoard("kill", 0)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (allow dup), got %d", len(entries))
	}
}

func TestGetBoardLimit(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 100})

	for i := 0; i < 10; i++ {
		_, _ = s.SetScore("level", "player", int64(100-i))
	}

	// 同一个玩家只会有一条记录，改用不同玩家测试 limit
	for i := 0; i < 10; i++ {
		_, _ = s.SetScore("level", "player"+string(rune('0'+i)), int64(100*(10-i)))
	}

	_, entries, err := s.GetBoard("level", 3)
	if err != nil {
		t.Fatalf("GetBoard failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries with limit, got %d", len(entries))
	}
}

// TestConcurrent 测试并发写入排行榜。
func TestConcurrent(t *testing.T) {
	s := New()
	_ = s.RegisterBoard(Board{ID: "level", Name: "等级排行", Desc: true, Capacity: 100})

	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func(n int) {
			for j := 0; j < 100; j++ {
				_, _ = s.SetScore("level", "player", int64(n*1000+j))
			}
			done <- struct{}{}
		}(i)
	}
	for i := 0; i < 10; i++ {
		<-done
	}

	_, entries, _ := s.GetBoard("level", 0)
	if len(entries) > 100 {
		t.Fatalf("expected at most 100 entries (capacity), got %d", len(entries))
	}
}