package security

import (
	"testing"
	"time"
)

func TestSpeedLimitRule(t *testing.T) {
	rule := SpeedLimitRule(10.0) // 10 格/秒
	now := time.Now()

	// 正常移动
	report := rule.Check("p1", Action{Type: "move", X: 0, Y: 0, Timestamp: now})
	if report != nil {
		t.Fatalf("unexpected report for first move: %+v", report)
	}

	// 正常速度移动（5 格/秒）
	report = rule.Check("p1", Action{Type: "move", X: 5, Y: 0, Timestamp: now.Add(time.Second)})
	if report != nil {
		t.Fatalf("unexpected report for normal speed: %+v", report)
	}

	// 超速移动（30 格/秒）
	report = rule.Check("p1", Action{Type: "move", X: 35, Y: 0, Timestamp: now.Add(2 * time.Second)})
	if report == nil {
		t.Fatal("expected report for overspeed")
	}
	if report.Severity != SeverityMedium && report.Severity != SeverityHigh {
		t.Fatalf("expected medium or high severity, got %s", report.Severity)
	}
}

func TestAttackFrequencyRule(t *testing.T) {
	rule := AttackFrequencyRule(3, time.Second)
	now := time.Now()

	// 3 次攻击应该通过
	for i := 0; i < 3; i++ {
		report := rule.Check("p1", Action{Type: "attack", Timestamp: now.Add(time.Duration(i) * 100 * time.Millisecond)})
		if report != nil {
			t.Fatalf("unexpected report for attack %d: %+v", i+1, report)
		}
	}

	// 第 4 次应该触发
	report := rule.Check("p1", Action{Type: "attack", Timestamp: now.Add(400 * time.Millisecond)})
	if report == nil {
		t.Fatal("expected report for excessive attacks")
	}
}

func TestGoldRateRule(t *testing.T) {
	rule := GoldRateRule(1000, time.Minute)
	now := time.Now()

	// 正常获得
	report := rule.Check("p1", Action{Type: "pickup", Value: 500, Timestamp: now})
	if report != nil {
		t.Fatalf("unexpected report: %+v", report)
	}

	// 超过限制
	report = rule.Check("p1", Action{Type: "pickup", Value: 600, Timestamp: now.Add(10 * time.Second)})
	if report == nil {
		t.Fatal("expected report for excessive gold gain")
	}
}

func TestDetector(t *testing.T) {
	d := NewDetector()
	d.AddRule(SpeedLimitRule(10.0))
	d.AddRule(AttackFrequencyRule(5, time.Second))

	now := time.Now()

	reports := d.Check("p1", Action{Type: "move", X: 0, Y: 0, Timestamp: now})
	if len(reports) != 0 {
		t.Fatalf("expected 0 reports, got %d", len(reports))
	}

	reports = d.Check("p1", Action{Type: "move", X: 100, Y: 0, Timestamp: now.Add(time.Second)})
	if len(reports) == 0 {
		t.Fatal("expected at least 1 report for speed violation")
	}
}

func TestAttackFrequencyCleanup(t *testing.T) {
	rule := AttackFrequencyRule(2, 500*time.Millisecond)
	now := time.Now()

	// 2 次攻击
	rule.Check("p1", Action{Type: "attack", Timestamp: now})
	rule.Check("p1", Action{Type: "attack", Timestamp: now.Add(100 * time.Millisecond)})

	// 等待旧记录过期
	report := rule.Check("p1", Action{Type: "attack", Timestamp: now.Add(600 * time.Millisecond)})
	if report != nil {
		t.Fatalf("expected no report after cleanup, got: %+v", report)
	}
}