VERSION ?= 1.0.0

.PHONY: dev build run docker docker-run fpk fpk-arm clean

dev:
	NACRE_DATA=./data NACRE_MODE=bare go run ./cmd/nacre

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/nacre ./cmd/nacre

run: build
	NACRE_DATA=./data NACRE_MODE=bare ./dist/nacre

docker:
	docker build -t nacre:$(VERSION) -t nacre:latest .

docker-run:
	docker run -d --name nacre --restart unless-stopped -p 8420:8420 -v nacre-data:/data nacre:latest

fpk:
	VERSION=$(VERSION) bash fpk/build.sh

fpk-arm:
	VERSION=$(VERSION) ARCH=arm64 bash fpk/build.sh

clean:
	rm -rf dist .build data
