VERSION ?= $(shell cat VERSION 2>/dev/null || echo 0.0.0)

.PHONY: dev build run docker docker-run fpk fpk-arm clean version bump-patch bump-minor

dev:
	LS_SSH_DATA=./data LS_SSH_MODE=bare go run ./cmd/ls-ssh

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/ls-ssh ./cmd/ls-ssh

run: build
	LS_SSH_DATA=./data LS_SSH_MODE=bare ./dist/ls-ssh

docker:
	docker build --build-arg VERSION=$(VERSION) -t ls-ssh:$(VERSION) -t ls-ssh:latest .

docker-run:
	docker run -d --name ls-ssh --restart unless-stopped -p 8420:8420 -v ls-ssh-data:/data ls-ssh:latest

fpk:
	VERSION=$(VERSION) KEY="$(KEY)" CERT="$(CERT)" NOSIGN="$(NOSIGN)" bash fpk/build.sh

fpk-arm:
	VERSION=$(VERSION) ARCH=arm64 KEY="$(KEY)" CERT="$(CERT)" NOSIGN="$(NOSIGN)" bash fpk/build.sh

version:
	@echo $(VERSION)

# 1.1.0 → 1.1.1
bump-patch:
	@awk -F. 'NF==3{printf "%d.%d.%d\n", $$1, $$2, $$3+1}' VERSION > VERSION.tmp && mv VERSION.tmp VERSION
	@echo "→ $$(cat VERSION)"

# 1.1.0 → 1.2.0
bump-minor:
	@awk -F. 'NF==3{printf "%d.%d.0\n", $$1, $$2+1}' VERSION > VERSION.tmp && mv VERSION.tmp VERSION
	@echo "→ $$(cat VERSION)"

clean:
	rm -rf dist .build data
