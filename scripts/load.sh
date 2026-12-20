#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
rate="${1:-1000}"
duration="${2:-2m}"
mode="${3:-write}"
namespace=highload-final

if [[ ! "$rate" =~ ^[1-9][0-9]{0,3}$ || ! "$duration" =~ ^[1-9][0-9]*[sm]$ || ( "$mode" != write && "$mode" != read ) ]]; then
  echo 'Использование: bash scripts/load.sh RPS ВРЕМЯ [write|read], например 500 5m' >&2
  exit 2
fi
k() { minikube -p final kubectl -- "$@"; }
run="load-$(date +%Y%m%d-%H%M%S)"
mkdir -p evidence
echo "Нагрузочный тест: $rate запросов/с, длительность $duration, режим $mode"
k -n "$namespace" create configmap "$run" --from-file=test.js=load/k6.js
cat <<YAML | k -n "$namespace" apply -f -
apiVersion: batch/v1
kind: Job
metadata:
  name: $run
spec:
  backoffLimit: 0
  activeDeadlineSeconds: 1200
  template:
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      containers:
        - name: k6
          image: grafana/k6:0.57.0
          args: [run, /test/test.js]
          env:
            - name: RATE
              value: "$rate"
            - name: DURATION
              value: "$duration"
            - name: MODE
              value: "$mode"
            - name: BASE_URL
              value: http://ingress-nginx-controller.ingress-nginx.svc.cluster.local
          volumeMounts:
            - name: test
              mountPath: /test
      volumes:
        - name: test
          configMap:
            name: $run
YAML
(
  while true; do
    date '+%Y-%m-%d %H:%M:%S %z'
    k -n "$namespace" get hpa telemetry || true
    k -n "$namespace" top pods -l app=telemetry || true
    sleep 10
  done
) > "evidence/$run-scaling.log" 2>&1 &
watcher=$!
trap 'kill "$watcher" 2>/dev/null || true' EXIT

load_status=0
k -n "$namespace" logs -f "job/$run" --pod-running-timeout=180s 2>&1 | tee "evidence/$run-k6.log" || load_status=$?
k -n "$namespace" describe hpa telemetry > "evidence/$run-hpa.log"
k -n "$namespace" get "job/$run" -o yaml > "evidence/$run-job.yaml"
k -n "$namespace" wait --for=condition=complete "job/$run" --timeout=10s
exit "$load_status"
