package main

import (
	"net"
	"testing"
)

func TestListenForDemoCandidatesFallsBackWhenPrimaryIsBusy(t *testing.T) {
	t.Helper()

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy port: %v", err)
	}
	defer busy.Close()

	listener, selected, err := listenForDemoCandidates([]string{
		busy.Addr().String(),
		"127.0.0.1:0",
	})
	if err != nil {
		t.Fatalf("listen with fallback: %v", err)
	}
	defer listener.Close()

	if listener.Addr().String() == busy.Addr().String() {
		t.Fatal("expected fallback listener to use a different address")
	}
	if selected == busy.Addr().String() {
		t.Fatal("expected selected address to report fallback address")
	}
}
