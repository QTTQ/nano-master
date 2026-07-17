package app_test

import (
	"context"
	"sync"
	"testing"

	"github.com/QTTQ/nano-master/app"
	rt "github.com/QTTQ/nano-master/runtime"
)

func TestAppLifecycle(t *testing.T) {
	application := app.New(app.Config{})
	if application.Runtime() == nil {
		t.Fatal("expected runtime")
	}
	if err := application.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := application.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-application.Done():
	default:
		t.Fatal("expected stopped app")
	}
}

func TestZeroValueAppCreatesOneRuntimeConcurrently(t *testing.T) {
	var application app.App
	results := make(chan *rt.Runtime, 32)
	var group sync.WaitGroup
	for range 32 {
		group.Add(1)
		go func() { defer group.Done(); results <- application.Runtime() }()
	}
	group.Wait()
	close(results)
	var first *rt.Runtime
	for current := range results {
		if current == nil {
			t.Fatal("expected runtime")
		}
		if first == nil {
			first = current
		}
		if current != first {
			t.Fatal("multiple runtime instances")
		}
	}
}

func TestZeroValueAppConcurrentLifecycleIsRaceFree(t *testing.T) {
	var application app.App
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var group sync.WaitGroup
	for index := 0; index < 128; index++ {
		group.Add(1)
		go func(operation int) {
			defer group.Done()
			switch operation % 4 {
			case 0:
				_ = application.Runtime()
			case 1:
				_ = application.Start(ctx)
			case 2:
				_ = application.Stop(context.Background())
			case 3:
				_ = application.Done()
			}
		}(index)
	}
	group.Wait()
	if application.Runtime() == nil {
		t.Fatal("expected one runtime after concurrent lifecycle calls")
	}
}
