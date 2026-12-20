#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
docker version --format 'Версия Docker: {{.Server.Version}}'

minikube -p final start --driver=docker --container-runtime=containerd --cpus=4 --memory=4096
minikube -p final addons enable metrics-server
minikube -p final addons enable ingress
minikube -p final kubectl -- get nodes -o wide
