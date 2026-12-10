package godot

import (
	"encoding/json"
	"testing"
)

// TestTurnRatingCommandValidate 校验评级命令的稳定身份字段。
func TestTurnRatingCommandValidate(t *testing.T) {
	cases := []struct {
		name    string
		command TurnRatingCommand
		wantErr bool
	}{
		{name: "完整命令通过", command: TurnRatingCommand{PlayerID: "hero", EffectID: "perfect"}, wantErr: false},
		{name: "缺少玩家", command: TurnRatingCommand{EffectID: "perfect"}, wantErr: true},
		{name: "缺少评级凭证", command: TurnRatingCommand{PlayerID: "hero"}, wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.command.Validate()
			if testCase.wantErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !testCase.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

// TestTurnActionCommandValidate 校验行动命令必须带目标和行动类别。
func TestTurnActionCommandValidate(t *testing.T) {
	cases := []struct {
		name    string
		command TurnActionCommand
		wantErr bool
	}{
		{
			name:    "技能行动通过",
			command: TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindSkill, SkillID: "skill-a"},
			wantErr: false,
		},
		{
			name:    "普攻不需要技能标识",
			command: TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindBasic},
			wantErr: false,
		},
		{
			name:    "缺少玩家",
			command: TurnActionCommand{TargetID: "slime", Kind: TurnActionKindBasic},
			wantErr: true,
		},
		{
			name:    "缺少目标",
			command: TurnActionCommand{PlayerID: "hero", Kind: TurnActionKindBasic},
			wantErr: true,
		},
		{
			name:    "未知行动类别",
			command: TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: "teleport"},
			wantErr: true,
		},
		{
			name:    "技能行动缺少技能标识",
			command: TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindSkill},
			wantErr: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.command.Validate()
			if testCase.wantErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !testCase.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

// TestTurnMessagesRoundTrip 验证回合制消息能通过统一信封编解码。
//
// 客户端 SDK 依赖 type 字段做路由，因此三种回合消息都必须走同一套 Envelope。
func TestTurnMessagesRoundTrip(t *testing.T) {
	rating := TurnRatingCommand{PlayerID: "hero", EffectID: "perfect"}
	data, err := Encode(MessageTurnRating, rating)
	if err != nil {
		t.Fatalf("encode rating: %v", err)
	}
	var decodedRating TurnRatingCommand
	if err := Decode(data, MessageTurnRating, &decodedRating); err != nil {
		t.Fatalf("decode rating: %v", err)
	}
	if decodedRating != rating {
		t.Fatalf("rating round trip = %+v, want %+v", decodedRating, rating)
	}

	action := TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindSkill, SkillID: "skill-a"}
	data, err = Encode(MessageTurnAction, action)
	if err != nil {
		t.Fatalf("encode action: %v", err)
	}
	var decodedAction TurnActionCommand
	if err := Decode(data, MessageTurnAction, &decodedAction); err != nil {
		t.Fatalf("decode action: %v", err)
	}
	if decodedAction != action {
		t.Fatalf("action round trip = %+v, want %+v", decodedAction, action)
	}

	state := TurnState{
		Phase:          "awaiting_actor",
		Round:          2,
		CurrentActorID: "hero",
		CurrentSide:    "player",
		Participants:   []TurnParticipantState{{ActorID: "hero", Side: "player", Health: 80, MaxHP: 100, Alive: true}},
	}
	data, err = Encode(MessageTurnState, state)
	if err != nil {
		t.Fatalf("encode state: %v", err)
	}
	var decodedState TurnState
	if err := Decode(data, MessageTurnState, &decodedState); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if decodedState.Phase != state.Phase || decodedState.Round != state.Round || decodedState.CurrentActorID != state.CurrentActorID {
		t.Fatalf("state round trip = %+v, want %+v", decodedState, state)
	}
	if len(decodedState.Participants) != 1 || decodedState.Participants[0].ActorID != "hero" {
		t.Fatalf("state participants = %+v", decodedState.Participants)
	}
}

// TestTurnStateCarriesPendingRating 验证待定评级能通过状态推送给客户端。
//
// 客户端必须能区分"没听清，请再念一遍"和"念错了"，
// 否则无法实现重念提示，因此状态里必须带上本次评级结果。
func TestTurnStateCarriesPendingRating(t *testing.T) {
	state := TurnState{
		Phase:          "awaiting_actor",
		Round:          1,
		CurrentActorID: "hero",
		CurrentSide:    "player",
		LastRating:     "pending",
	}
	data, err := Encode(MessageTurnState, state)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var decoded TurnState
	if err := Decode(data, MessageTurnState, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.LastRating != "pending" {
		t.Fatalf("last rating = %q, want pending", decoded.LastRating)
	}
}

// TestTurnStateOmitsEmptyOptionalFields 验证可选字段为空时不污染 JSON。
//
// 战斗未结束时不应出现 outcome 字段，避免客户端误判为已结算。
func TestTurnStateOmitsEmptyOptionalFields(t *testing.T) {
	data, err := Encode(MessageTurnState, TurnState{Phase: "awaiting_actor", Round: 1})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	payload, ok := raw["payload"].(map[string]any)
	if !ok {
		t.Fatalf("payload = %T, want object", raw["payload"])
	}
	if _, exists := payload["outcome"]; exists {
		t.Fatal("outcome should be omitted while battle is running")
	}
	if _, exists := payload["lastRating"]; exists {
		t.Fatal("lastRating should be omitted when no rating submitted")
	}
}
