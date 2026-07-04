package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	demo, err := newDemoServer()
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := demo.close(); err != nil {
			log.Printf("close demo: %v", err)
		}
	}()

	addr := os.Getenv("DEMO_ADDR")
	listener, selectedAddr, err := listenForDemoAddr(addr)
	if err != nil {
		log.Fatal(err)
	}
	if addr == "" && selectedAddr != defaultDemoListenCandidates[0] {
		log.Printf("default port %s is unavailable, fallback to %s", defaultDemoListenCandidates[0], selectedAddr)
	}
	log.Printf("web mmo demo listening on %s", demoURL(selectedAddr))
	if err := http.Serve(listener, demo.handler()); err != nil {
		log.Fatal(err)
	}
}
