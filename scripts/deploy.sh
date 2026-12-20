#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
namespace=highload-final

docker version --format 'Версия Docker: {{.Server.Version}}'
k() { minikube -p final kubectl -- "$@"; }
h() { helm --kube-context final --namespace "$namespace" "$@"; }

docker build -t telemetry-go:1.1 .
docker image inspect telemetry-go:1.1 --format 'Размер образа: {{.Size}} байт'
minikube -p final image load telemetry-go:1.1

k create namespace "$namespace" --dry-run=client -o yaml | k apply -f -
h upgrade --install telemetry-redis oci://registry-1.docker.io/bitnamicharts/redis \
  --version 22.0.5 -f k8s/redis-values.yaml --wait --timeout 5m
k -n "$namespace" apply -f k8s/app.yaml
k -n "$namespace" rollout status deployment/telemetry --timeout=180s

helm repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update
helm repo add grafana https://grafana.github.io/helm-charts --force-update
h upgrade --install telemetry-prometheus prometheus-community/prometheus \
  --version 31.0.2 -f monitoring/prometheus-values.yaml --wait --timeout 5m
k -n "$namespace" create configmap telemetry-dashboards \
  --from-file=monitoring/load.json --from-file=monitoring/anomalies.json \
  --from-file=monitoring/scaling.json --dry-run=client -o yaml | k apply -f -
k -n "$namespace" label configmap telemetry-dashboards grafana_dashboard=1 --overwrite
h upgrade --install telemetry-grafana grafana/grafana \
  --version 10.5.15 -f monitoring/grafana-values.yaml --wait --timeout 5m

h list
k -n "$namespace" get pods,hpa,ingress
