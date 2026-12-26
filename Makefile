.PHONY: build build-gui run run-gui test fmt vet lint

build:
	go build -o bin/yearcollage ./cmd/yearcollage

build-gui:
	go build -o bin/yearcollage-gui ./cmd/yearcollage-gui

run:
	go run ./cmd/yearcollage --input ./bilder --output collage.jpg

run-gui:
	go run ./cmd/yearcollage-gui

fmt:
	gofmt -w ./cmd ./internal

vet:
	go vet ./...

test:
	go test ./...

lint: vet
	@echo "add golangci-lint here when ready"
