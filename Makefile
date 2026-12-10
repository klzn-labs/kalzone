IMAGE := adrianozdp/platform-controlplane
VERSION := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

.PHONY: run test test-install e2e-install lint docker

run:
	go run ./cmd/controlplane

test:
	go test -p 1 -count=1 ./...

test-install:
	bash install/test/installer.sh
	bash install/test/provisioner.sh

e2e-install:
	docker build --target controlplane -t adrianozdp/kalzone-controlplane:ci .
	docker build --target agent -t adrianozdp/kalzone-agent:ci .
	docker build --target queued -t adrianozdp/kalzone-queued:ci .
	bash install/test/e2e.sh

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

docker:
	docker build --target controlplane -t $(IMAGE):$(VERSION) .
	docker build --target agent -t adrianozdp/platform-agent:$(VERSION) .
