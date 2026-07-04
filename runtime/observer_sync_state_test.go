package runtime

import "testing"

func TestObserverSyncStateNeedsUpdatePerFieldRevision(t *testing.T) {
	state := newObserverSyncState("hero")
	state.MarkSent("actor-1", InterestLayerCore, ObserverObjectRevisions{
		Transform: 3,
		Vital:     2,
	})

	delta := state.PendingRevisions("actor-1", ObserverObjectRevisions{
		Transform: 3,
		Vital:     5,
	})
	if delta.Transform != 0 {
		t.Fatalf("expected transform revision to stay clean, got %+v", delta)
	}
	if delta.Vital != 5 {
		t.Fatalf("expected vital revision 5 to be pending, got %+v", delta)
	}
}

func TestObserverSyncStateBumpsInterestRevisionOnLayerChange(t *testing.T) {
	state := newObserverSyncState("hero")
	before := state.InterestRevision()
	state.MarkSent("actor-1", InterestLayerNear, ObserverObjectRevisions{Transform: 1})
	state.MarkSent("actor-1", InterestLayerCore, ObserverObjectRevisions{Transform: 1})
	if state.InterestRevision() <= before {
		t.Fatalf("expected interest revision to advance after layer change")
	}
}

func TestObserverSyncStateRemoveObjectAllowsResendAfterReenter(t *testing.T) {
	state := newObserverSyncState("hero")
	state.MarkSent("actor-1", InterestLayerCore, ObserverObjectRevisions{
		Transform: 7,
		Vital:     4,
	})

	state.RemoveObject("actor-1")

	delta := state.PendingRevisions("actor-1", ObserverObjectRevisions{
		Transform: 2,
		Vital:     1,
	})
	if delta.Transform != 2 || delta.Vital != 1 {
		t.Fatalf("expected object cache removal to force resend, got %+v", delta)
	}
}

func TestObserverSyncStateReplaysStoredDeltaFrames(t *testing.T) {
	state := newObserverSyncState("hero")
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 11})
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 12})

	frames, ok := state.FramesAfter(10)
	if !ok {
		t.Fatal("expected frame replay window hit")
	}
	if len(frames) != 2 || frames[0].FrameVersion != 11 || frames[1].FrameVersion != 12 {
		t.Fatalf("unexpected replay frames: %+v", frames)
	}
}

func TestObserverSyncStateRejectsReplayAfterDuplicateFrameVersion(t *testing.T) {
	state := newObserverSyncState("hero")
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 11})
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 11})

	frames, ok := state.FramesAfter(10)
	if ok {
		t.Fatalf("expected duplicate frame version to invalidate replay, got %+v", frames)
	}
}

func TestObserverSyncStateRejectsReplayAfterOutOfOrderFrameVersion(t *testing.T) {
	state := newObserverSyncState("hero")
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 12})
	state.AppendFrame(ObserverSyncFrame{FrameVersion: 11})

	frames, ok := state.FramesAfter(10)
	if ok {
		t.Fatalf("expected out-of-order frame version to invalidate replay, got %+v", frames)
	}
}

func TestObserverSyncFrameUsesInterestRevisionField(t *testing.T) {
	frame := ObserverSyncFrame{InterestRevision: 9}
	if frame.InterestRevision != 9 {
		t.Fatalf("expected interest revision field to be preserved, got %+v", frame)
	}
}
