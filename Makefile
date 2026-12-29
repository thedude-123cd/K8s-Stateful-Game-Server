.PHONY: help status clean

help: ## Show available targets for the K8s Stateful Game Server project
	@echo "Stateful Game Server K8s Research Workspace"
	@echo "Planned targets (to be populated during Weeks 1-10):"
	@echo "  make cluster-up     - Create local multi-node Kind cluster"
	@echo "  make platform-up    - Install Agones, Prometheus/Grafana & Argo CD via Helm"
	@echo "  make build-gs       - Build multi-stage Game Server Docker image"
	@echo "  make build-webhook  - Build Custom Webhook Autoscaler image"
	@echo "  make bench-normal   - Run Steady State + Flash Crowd benchmark"
	@echo "  make cluster-down   - Tear down local Kind cluster"

status: ## Check cluster and Agones pods status
	kubectl get nodes
	kubectl get pods -n agones-system
