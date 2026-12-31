.PHONY: help env-check env-wsl env-tools cluster-up cluster-up-monitoring security-scan status cluster-down gs-test gs-vet gs-image gs-scan

POWERSHELL := powershell -ExecutionPolicy Bypass -File

help: ## Show targets for Low-RAM Nakama + Agones Zero-Trust K8s Research Stack
	@echo "Low-Resource Stateful Game Server & Defense-in-Depth K8s Stack (120 CCU / 30x 2v2)"
	@echo "Phase 1 Targets:"
	@echo "  make env-check              - Audit RAM, Disk, .wslconfig, Docker & CLI tools (read-only)"
	@echo "  make env-wsl                - Write 3840MB memory-capped .wslconfig in C:\\Users\\<user>\\.wslconfig"
	@echo "  make env-tools              - Install missing Go, Kind, Helm & Trivy via winget"
	@echo "  make cluster-up             - Bootstrap Kind v1.35 + Calico + TLS 1.3 + Lean Agones + Nakama/Postgres"
	@echo "  make cluster-up-monitoring  - Same as cluster-up plus Lean Prometheus & Grafana (< 360MB)"
	@echo "  make security-scan          - Scan infra/k8s manifests for HIGH/CRITICAL misconfigs with Trivy"
	@echo "  make status                 - Show cluster nodes, pods, NetworkPolicies & resource usage"
	@echo "  make cluster-down           - Delete local Kind cluster cleanly"
	@echo "Phase 2 Targets (gameserver/):"
	@echo "  make gs-test                - Run hermetic Go unit tests (no network/cluster)"
	@echo "  make gs-vet                 - Run go vet on the gameserver module"
	@echo "  make gs-image               - Build multi-room GameServer image (multi-stage, Trivy-ready)"
	@echo "  make gs-scan                - Trivy scan gameserver/ for HIGH/CRITICAL findings"

env-check: ## Read-only audit of host resources and tools
	$(POWERSHELL) .\infra\windows\setup-low-ram-env.ps1 -CheckOnly

env-wsl: ## Apply low-RAM .wslconfig (3840MB cap in C:\Users\<user>\.wslconfig)
	$(POWERSHELL) .\infra\windows\setup-low-ram-env.ps1 -ApplyWslConfig

env-tools: ## Install missing Go, Kind, Helm, Trivy via winget
	$(POWERSHELL) .\infra\windows\setup-low-ram-env.ps1 -InstallTools

cluster-up: ## Deploy Phase 1 Zero-Trust K8s stack (core profile)
	$(POWERSHELL) .\infra\cluster\deploy-phase1.ps1

cluster-up-monitoring: ## Deploy Phase 1 Zero-Trust K8s stack + Lean Prometheus/Grafana
	$(POWERSHELL) .\infra\cluster\deploy-phase1.ps1 -WithMonitoring -RunTrivyConfigScan

security-scan: ## Run Trivy IaC misconfiguration scan on Kubernetes manifests
	trivy config .\infra\k8s --severity HIGH,CRITICAL

status: ## Check cluster pods, NetworkPolicies, and Agones status
	kubectl get nodes -o wide
	kubectl get pods -A
	kubectl get networkpolicies -n game-backend
	kubectl get networkpolicies -n game-fleet

cluster-down: ## Tear down Kind cluster to free all WSL2 RAM
	kind delete cluster --name gameserver-zerotrust

gs-test: ## Run Phase 2 gameserver unit tests (dependency-free, hermetic)
	cd gameserver && go test ./...

gs-vet: ## Run go vet on the gameserver module
	cd gameserver && go vet ./...

gs-image: ## Build stateful-gs/multiroom-gameserver:0.1.0 (matches Fleet template)
	docker build -t stateful-gs/multiroom-gameserver:0.1.0 .\gameserver

gs-scan: ## Trivy scan gameserver/ sources & Dockerfile (HIGH/CRITICAL must be 0)
	trivy fs .\gameserver --severity HIGH,CRITICAL
