package world

import (
	"errors"
	"fmt"
	"time"

	"github.com/QTTQ/nano-master/game"
)

// NewInstanceSceneFromContent 按副本配置创建场景并生成首波怪物。
// 后续波次由独立编排器推进，避免把副本流程写进 Scene 核心循环。
func NewInstanceSceneFromContent(content game.Content, instanceID string, interval time.Duration) (*Scene, error) {
	if err := content.Validate(); err != nil {
		return nil, err
	}
	instance, ok := content.Instance(instanceID)
	if !ok {
		return nil, errors.New("instance content not found")
	}
	if len(instance.Waves) == 0 {
		return nil, errors.New("instance content requires waves")
	}
	scene := NewScene(instance.ID, interval)
	for index, monsterID := range instance.Waves[0].MonsterIDs {
		definition, ok := content.Monster(monsterID)
		if !ok {
			return nil, errors.New("instance monster content not found")
		}
		actorID := instance.ID + ":wave-1:" + monsterID + ":" + fmt.Sprint(index+1)
		monster, err := NewMonsterInstanceFromContent(actorID, definition)
		if err != nil {
			return nil, err
		}
		scene.Enter(monster)
		if definition.AIID != "" {
			driver, err := NewConfiguredAIDriverForMonster(actorID, definition.ID, content)
			if err != nil {
				return nil, err
			}
			scene.AddDriver(driver)
		}
	}
	return scene, nil
}
