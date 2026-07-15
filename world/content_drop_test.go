package world_test

import (
	"testing"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestResolveMonsterDropUsesContentDropTable(t *testing.T) {
	content := game.Content{
		Monsters:   []game.Monster{{ID: "slime", MaxHP: 1, DropTableID: "slime-drop"}},
		DropTables: []game.DropTable{{ID: "slime-drop", Entries: []game.DropEntry{{ItemID: "coin", Weight: 1}}}},
	}
	drop, ok, err := world.ResolveMonsterDrop(content, "slime", 0)
	if err != nil || !ok || drop.ItemID != "coin" {
		t.Fatalf("drop=%#v ok=%v err=%v", drop, ok, err)
	}
}
