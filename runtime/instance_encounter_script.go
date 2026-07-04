package runtime

import (
	"github.com/QTTQ/nano-masterai/instances"
	"github.com/QTTQ/nano-masterai/matchmaking"
)

// InstanceEncounterContext 表示一次副本流程钩子触发时对脚本暴露的统一上下文。
// 这里故意只暴露实例元数据和流程快照，避免脚本直接耦合运行时内部表结构。
type InstanceEncounterContext struct {
	Instance matchmaking.Instance `json:"instance"`
	Progress instances.Progress   `json:"progress"`
}

// InstanceEncounterScript 描述一个副本模板可挂接的统一脚本入口。
// 各回调都是可选的；如果某个回调返回错误，表示编排逻辑执行失败，但不会自动回滚已经推进的基础流程状态。
type InstanceEncounterScript struct {
	OnStarted       func(*Runtime, InstanceEncounterContext) error
	OnWaveAdvanced  func(*Runtime, InstanceEncounterContext) error
	OnBossCompleted func(*Runtime, InstanceEncounterContext) error
	OnFailed        func(*Runtime, InstanceEncounterContext) error
	OnReset         func(*Runtime, InstanceEncounterContext) error
	OnClosing       func(*Runtime, InstanceEncounterContext) error
	OnClosed        func(*Runtime, InstanceEncounterContext) error
}

type instanceEncounterHook int

const (
	instanceEncounterHookStarted instanceEncounterHook = iota + 1
	instanceEncounterHookWaveAdvanced
	instanceEncounterHookBossCompleted
	instanceEncounterHookFailed
	instanceEncounterHookReset
	instanceEncounterHookClosing
	instanceEncounterHookClosed
)

// SetInstanceEncounterScript 为指定副本模板注册一份统一编排脚本。
// 当 sceneTemplateID 为空时，这份脚本会作为默认脚本，用于所有未命中专属模板的实例。
func (r *Runtime) SetInstanceEncounterScript(sceneTemplateID string, script InstanceEncounterScript) {
	r.instanceEncounterScriptMu.Lock()
	defer r.instanceEncounterScriptMu.Unlock()

	if r.instanceEncounterScripts == nil {
		r.instanceEncounterScripts = map[string]InstanceEncounterScript{}
	}
	r.instanceEncounterScripts[sceneTemplateID] = script
}

// DeleteInstanceEncounterScript 删除指定副本模板上的统一编排脚本。
func (r *Runtime) DeleteInstanceEncounterScript(sceneTemplateID string) {
	r.instanceEncounterScriptMu.Lock()
	defer r.instanceEncounterScriptMu.Unlock()

	delete(r.instanceEncounterScripts, sceneTemplateID)
}

// LookupInstanceEncounterScript 返回指定副本模板当前命中的统一编排脚本。
// 它会先查模板专属脚本，再回退到空模板 ID 对应的默认脚本。
func (r *Runtime) LookupInstanceEncounterScript(sceneTemplateID string) (InstanceEncounterScript, bool) {
	r.instanceEncounterScriptMu.RLock()
	defer r.instanceEncounterScriptMu.RUnlock()

	if script, ok := r.instanceEncounterScripts[sceneTemplateID]; ok {
		return script, true
	}
	script, ok := r.instanceEncounterScripts[""]
	return script, ok
}

func (r *Runtime) runInstanceEncounterHook(instance matchmaking.Instance, progress instances.Progress, hook instanceEncounterHook) error {
	script, ok := r.LookupInstanceEncounterScript(instance.SceneTemplateID)
	if !ok {
		return nil
	}

	ctx := InstanceEncounterContext{
		Instance: cloneInstanceEncounterMatchmakingInstance(instance),
		Progress: progress,
	}

	var fn func(*Runtime, InstanceEncounterContext) error
	switch hook {
	case instanceEncounterHookStarted:
		fn = script.OnStarted
	case instanceEncounterHookWaveAdvanced:
		fn = script.OnWaveAdvanced
	case instanceEncounterHookBossCompleted:
		fn = script.OnBossCompleted
	case instanceEncounterHookFailed:
		fn = script.OnFailed
	case instanceEncounterHookReset:
		fn = script.OnReset
	case instanceEncounterHookClosing:
		fn = script.OnClosing
	case instanceEncounterHookClosed:
		fn = script.OnClosed
	default:
		return nil
	}
	if fn == nil {
		return nil
	}
	return fn(r, ctx)
}

func cloneInstanceEncounterMatchmakingInstance(instance matchmaking.Instance) matchmaking.Instance {
	instance.PlayerIDs = append([]string(nil), instance.PlayerIDs...)
	return instance
}
