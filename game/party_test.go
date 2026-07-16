package game

import "testing"

func TestPartyAddsUniqueMembersWithinCapacity(t *testing.T) {
	party, err := NewParty("party-1", "leader", 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := party.Add("member"); err != nil {
		t.Fatal(err)
	}
	if err := party.Add("extra"); err == nil {
		t.Fatal("expected capacity error")
	}
	if len(party.Members()) != 2 {
		t.Fatalf("members = %#v", party.Members())
	}
}

func TestPartyExposesStableIDAndMembership(t *testing.T) {
	party, err := NewParty("party-1", "leader", 4)
	if err != nil {
		t.Fatal(err)
	}
	if party.ID() != "party-1" || !party.Has("leader") || party.Has("missing") {
		t.Fatalf("party identity or membership is incorrect")
	}
}
