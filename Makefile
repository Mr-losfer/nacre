VERSION ?= $(shell cat VERSION 2>/dev/null || echo 0.0.0)

.PHONY: dev build run docker docker-run fpk fpk-arm clean version bump-patch bump-minor

dev:
	NACRE_DATA=./data NACRE_MODE=bare go run ./cmd/nacre

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/nacre ./cmd/nacre

run: build
	NACRE_DATA=./data NACRE_MODE=bare ./dist/nacre

docker:
	docker build --build-arg VERSION=$(VERSION) -t nacre:$(VERSION) -t nacre:latest .

docker-run:
	docker run -d --name nacre --restart unless-stopped -p 8420:8420 -v nacre-data:/data nacre:latest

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
