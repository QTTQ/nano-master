package main

import (
	"context"
	"log"
	"time"

	"github.com/QTTQ/nano-master"
	"github.com/QTTQ/nano-master/app"
	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
)

type monsterDriver struct {
	spawned bool
}

// Tick 在场景循环中生成并驱动演示怪物追踪最近玩家。
func (d *monsterDriver) Tick(scene *nano.Scene) {
	if !d.spawned {
		scene.Enter(nano.NewMonster("slime-1", 6, 2, 40))
		d.spawned = true
		return
	}

	monster := scene.Actor("slime-1")
	if monster == nil || !monster.Alive() {
		return
	}

	target := scene.FindNearestActor("slime-1", nano.ActorKindPlayer, 12)
	if target == nil {
		return
	}

	mx, my := monster.Position()
	tx, ty := target.Position()
	dx, dy := 0, 0
	if tx > mx {
		dx = 1
	} else if tx < mx {
		dx = -1
	}
	if ty > my {
		dy = 1
	} else if ty < my {
		dy = -1
	}
	if dx != 0 || dy != 0 {
		_ = scene.EnqueueCommand("slime-1", nano.MoveCommand{DX: dx, DY: dy})
	}
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := app.New(app.Config{})
	if err := a.Start(ctx); err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := a.Stop(context.Background()); err != nil {
			log.Fatal(err)
		}
	}()

	runtime := a.Runtime()
	scene := nano.NewScene("starter-field", 50*time.Millisecond)
	scene.AddDriver(&monsterDriver{})
	if err := scene.Start(ctx); err != nil {
		log.Fatal(err)
	}
	zone := nano.NewZone("starter-zone")
	zone.AddScene(scene)
	runtime.World().AddZone(zone)

	conn := connection.NewMemory("demo-conn")
	if _, err := runtime.ConnectPlayer(conn, "hero-1", "starter-zone", "starter-field"); err != nil {
		log.Fatal(err)
	}
	if err := runtime.MovePlayer("hero-1", 3, 2); err != nil {
		log.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if err := runtime.AttackActor("hero-1", "slime-1", 15); err != nil {
		log.Fatal(err)
	}
	if err := runtime.CastSkill("hero-1", "slime-1", "fireball", 21); err != nil {
		log.Fatal(err)
	}
	if err := runtime.Inventory().Grant("hero-1", "potion", 3); err != nil {
		log.Fatal(err)
	}

	welcome := mail.Message{Subject: "Welcome", Body: "Starter rewards"}
	welcome.Attachments = []inventory.ItemStack{
		{ItemID: "gold", Quantity: 100},
	}
	if _, err := runtime.Mail().SendToPlayer("hero-1", welcome); err != nil {
		log.Fatal(err)
	}
	if _, err := runtime.Broadcast().World("system.notice", map[string]string{"message": "server live"}); err != nil {
		log.Fatal(err)
	}

	time.Sleep(80 * time.Millisecond)
	for _, payload := range conn.Outbox() {
		log.Printf("event: %s", payload)
	}
}
