#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p evidence
run="evidence/smoke-$(date +%Y%m%d-%H%M%S)"
base=http://127.0.0.1:18080

minikube -p final kubectl -- -n ingress-nginx port-forward svc/ingress-nginx-controller 18080:80 > "$run-forward.log" 2>&1 &
forward=$!
trap 'kill "$forward" 2>/dev/null || true' EXIT
if ! curl -fs --retry 5 --retry-connrefused --max-time 5 "$base/metrics" > /dev/null; then
  echo 'Не удалось подключиться к сервису через Ingress' >&2
  cat "$run-forward.log" >&2
  exit 1
fi

send() {
  payload=$(printf '{"timestamp":"%s","cpu":%s,"rps":%s}' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$2")
  status=$(curl -fsS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$payload" "$base/metrics")
  [[ "$status" == 202 ]]
}

{
  for i in $(seq 1 25); do
    send 49 490
    send 51 510
  done
  send 90 900
  echo 'POST /metrics: принято 51 событие, статус 202'

  result=$(curl -fsS "$base/analyze")
  echo 'Результат анализа:'
  echo "$result"
  echo "$result" | grep -q '"samples":50'
  echo "$result" | grep -q '"ready":true'
  [[ $(echo "$result" | grep -o '"anomaly":true' | wc -l) -eq 2 ]]
  [[ $(curl -fsS "$base/analyze") == "$result" ]]
  echo 'GET /analyze: окно заполнено, аномалии обнаружены. Повторный ответ совпадает.'

  echo 'Счётчики Prometheus:'
  curl -fsS "$base/metrics" | grep -E '^telemetry_(events_total|anomalies_total|cache_reads_total|http_requests_total)'
} | tee "$run-result.log"
