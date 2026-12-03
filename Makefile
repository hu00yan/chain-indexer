APP ?= chain-indexer
WEB ?= chain-indexer-web
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
KIND_CLUSTER ?= chain-indexer
HELM_RELEASE ?= chain-indexer
NAMESPACE ?= chain-indexer
# Browser → API for Helm NodePorts (Kind hostPort 30080).
WEB_API_BASE ?= http://127.0.0.1:30080
WEB_WS_BASE ?= ws://127.0.0.1:30080
GO_PKGS := $(shell go list ./... | grep -v '/web/')

.PHONY: build test race web-build docker-build cluster-up deploy reconcile stress-test cluster-down helm-lint fmt

build:
	go build -o bin/indexer ./cmd/indexer
	go build -o bin/apiserver ./cmd/apiserver
	go build -o bin/reconciler ./cmd/reconciler
	go build -o bin/discover ./cmd/discover
	go build -o bin/sampler ./cmd/sampler
	go build -o bin/mockrpc ./cmd/mockrpc

test:
	go test $(GO_PKGS) -count=1

race:
	go test -race $(GO_PKGS) -count=1 -timeout 180s

web-build:
	cd web && npm install && npm run build

docker-build:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(APP):$(VERSION) .
	docker build \
	  --build-arg NEXT_PUBLIC_API_BASE=$(WEB_API_BASE) \
	  --build-arg NEXT_PUBLIC_WS_BASE=$(WEB_WS_BASE) \
	  -t $(WEB):$(VERSION) ./web

cluster-up:
	kind create cluster --config deployments/kind/kind-config.yaml || true
	kubectl create namespace $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	$(MAKE) docker-build VERSION=$(VERSION)
	kind load docker-image $(APP):$(VERSION) --name $(KIND_CLUSTER)
	kind load docker-image $(WEB):$(VERSION) --name $(KIND_CLUSTER)
	# Chart deps (avoid ImagePullBackOff on air-gapped / rate-limited Kind nodes).
	docker pull busybox:1.36 timescale/timescaledb:2.17.2-pg16 redis:7.4-alpine
	kind load docker-image busybox:1.36 --name $(KIND_CLUSTER)
	kind load docker-image timescale/timescaledb:2.17.2-pg16 --name $(KIND_CLUSTER)
	kind load docker-image redis:7.4-alpine --name $(KIND_CLUSTER)

deploy:
	helm upgrade --install $(HELM_RELEASE) deployments/helm/chain-indexer \
	  --namespace $(NAMESPACE) --create-namespace \
	  --reset-values \
	  --set images.app=$(APP):$(VERSION) \
	  --set images.web=$(WEB):$(VERSION)
	# Same :dev tag does not change the pod template hash — force pick-up of rebuilt images.
	kubectl -n $(NAMESPACE) rollout restart \
	  deploy/$(HELM_RELEASE)-chain-indexer-apiserver \
	  deploy/$(HELM_RELEASE)-chain-indexer-indexer-base \
	  deploy/$(HELM_RELEASE)-chain-indexer-web
	kubectl -n $(NAMESPACE) rollout status deploy/$(HELM_RELEASE)-chain-indexer-apiserver --timeout=180s
	kubectl -n $(NAMESPACE) rollout status deploy/$(HELM_RELEASE)-chain-indexer-web --timeout=180s
	kubectl -n $(NAMESPACE) rollout status deploy/$(HELM_RELEASE)-chain-indexer-indexer-base --timeout=180s

helm-lint:
	helm lint deployments/helm/chain-indexer
	helm template $(HELM_RELEASE) deployments/helm/chain-indexer >/tmp/chain-indexer-render.yaml
	@echo "helm template ok -> /tmp/chain-indexer-render.yaml"

reconcile:
	go run ./cmd/reconciler --window 100

stress-test:
	k6 run scripts/loadtest.k6.js

cluster-down:
	kind delete cluster --name $(KIND_CLUSTER) || true

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './web/*')

smoke-rpc:
	go run ./cmd/indexer --once-blocks 100 --allow-memory-fallback
