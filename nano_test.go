package nano_test

import (
	"testing"
	"time"

	nano "github.com/QTTQ/nano-master"
)

func TestRootPackageExposesMinimalGamePath(t *testing.T) {
	app := nano.New(nano.Config{})
	if app == nil || app.Runtime() == nil {
		t.Fatal("expected usable application")
	}
	world := nano.NewWorld()
	zone := nano.NewZone("field")
	scene := nano.NewScene("field-1", time.Millisecond)
	zone.AddScene(scene)
	world.AddZone(zone)
	if world.Scene("field", "field-1") != scene {
		t.Fatal("expected scene in world")
	}
}

func TestLoadContentFromRoot(t *testing.T) {
	content, err := nano.LoadContent([]byte(`{"maps":[{"id":"field","width":8,"height":8,"spawn":{"x":1,"y":1}}]}`))
	if err != nil || len(content.Maps) != 1 {
		t.Fatalf("content=%#v err=%v", content, err)
	}
}
