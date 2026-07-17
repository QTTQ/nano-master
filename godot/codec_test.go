package godot

import "testing"

func TestEncodeDecodeInputEnvelope(t *testing.T) {
	encoded, err := Encode(MessageInput, InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1})
	if err != nil {
		t.Fatal(err)
	}
	var command InputCommand
	if err := Decode(encoded, MessageInput, &command); err != nil {
		t.Fatal(err)
	}
	if command.PlayerID != "hero" || command.MoveX != 1 {
		t.Fatalf("command = %#v", command)
	}
}
