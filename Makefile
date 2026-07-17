.PHONY: test race vet check godot-check

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

check: test race vet

godot-check:
	gdlint examples/demo/godot/main.gd
	godot --headless --path examples/demo/godot -- --test-drop-reconcile
	godot --headless --path examples/demo/godot --quit-after 5
