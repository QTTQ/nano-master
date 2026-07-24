package godot

import "testing"

func TestInputCommandValidateRejectsInvalidSequenceAndPlayer(t *testing.T) {
	if err := (InputCommand{}).Validate(); err == nil {
		t.Fatal("expected empty input command to be rejected")
	}
	if err := (InputCommand{PlayerID: "hero", Sequence: 1}).Validate(); err != nil {
		t.Fatalf("valid input command: %v", err)
	}
}

func TestPredictionReconcilesAcknowledgedInputAndReplaysPendingInput(t *testing.T) {
	prediction := NewPrediction(Position{X: 0, Y: 0})
	prediction.ApplyLocal(InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1})
	prediction.ApplyLocal(InputCommand{PlayerID: "hero", Sequence: 2, MoveY: 1})

	position := prediction.Reconcile(StateSnapshot{AcknowledgedSequence: 1, Player: Position{X: 1, Y: 0}})
	if position != (Position{X: 1, Y: 1}) {
		t.Fatalf("position = %#v, want (1,1)", position)
	}
}

func TestInterpolatePositionUsesSnapshotFraction(t *testing.T) {
	position := InterpolatePosition(Position{X: 0, Y: 0}, Position{X: 10, Y: 4}, 0.5)
	if position != (Position{X: 5, Y: 2}) {
		t.Fatalf("position = %#v", position)
	}
}

func TestSkillCommandValidateRequiresTargetAndSkill(t *testing.T) {
	if err := (SkillCommand{PlayerID: "hero", Sequence: 1}).Validate(); err == nil {
		t.Fatal("expected missing skill command fields")
	}
}

func TestLoginCommandValidateRequiresPlayer(t *testing.T) {
	if err := (LoginCommand{}).Validate(); err == nil {
		t.Fatal("expected player id")
	}
}

func TestPickupCommandValidateRequiresDrop(t *testing.T) {
	if err := (PickupCommand{PlayerID: "hero", Sequence: 1}).Validate(); err == nil {
		t.Fatal("expected drop id")
	}
}

func TestPartyCommandValidateAcceptsJoin(t *testing.T) {
	if err := (PartyCommand{PlayerID: "hero", Action: PartyActionJoin}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestInstanceCommandValidateRequiresInstance(t *testing.T) {
	if err := (InstanceCommand{PlayerID: "hero"}).Validate(); err == nil {
		t.Fatal("expected instance id")
	}
}

func TestReturnCommandValidateRequiresPlayer(t *testing.T) {
	if err := (ReturnCommand{}).Validate(); err == nil {
		t.Fatal("expected player")
	}
}

func TestHeartbeatEnvelopeRoundTripsClientTimestamp(t *testing.T) {
	encoded, err := Encode(MessageHeartbeat, HeartbeatCommand{ClientTime: 42})
	if err != nil {
		t.Fatal(err)
	}
	var command HeartbeatCommand
	if err := Decode(encoded, MessageHeartbeat, &command); err != nil {
		t.Fatal(err)
	}
	if command.ClientTime != 42 {
		t.Fatalf("heartbeat command = %#v", command)
	}
}
