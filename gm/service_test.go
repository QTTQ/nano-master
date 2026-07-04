package gm_test

import (
	"context"
	"testing"

	"github.com/QTTQ/nano-masterai/gm"
)

func TestServiceRegistersAndExecutesCommand(t *testing.T) {
	svc := gm.New()
	if err := svc.Register("echo", func(_ context.Context, req gm.Request) (gm.Result, error) {
		return gm.Result{
			Message: req.Args["message"],
			Payload: map[string]string{"message": req.Args["message"]},
		}, nil
	}); err != nil {
		t.Fatalf("register command: %v", err)
	}

	result, err := svc.Execute(context.Background(), gm.Request{
		Name: "echo",
		Args: map[string]string{"message": "ok"},
	})
	if err != nil {
		t.Fatalf("execute command: %v", err)
	}
	if result.Message != "ok" {
		t.Fatalf("expected gm result message ok, got %s", result.Message)
	}
	payload, ok := result.Payload.(map[string]string)
	if !ok || payload["message"] != "ok" {
		t.Fatalf("expected gm result payload to keep structured message, got %#v", result.Payload)
	}

	if _, err := svc.Execute(context.Background(), gm.Request{Name: "missing"}); err == nil {
		t.Fatalf("expected unknown command to fail")
	}
}
