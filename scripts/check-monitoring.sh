#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p evidence
run="evidence/monitoring-$(date +%Y%m%d-%H%M%S)"
k() { minikube -p final kubectl -- -n highload-final "$@"; }

k port-forward svc/telemetry-prometheus-server 19090:80 > "$run-prometheus.log" 2>&1 &
prom_pid=$!
k port-forward svc/telemetry-prometheus-alertmanager 19093:9093 > "$run-alertmanager.log" 2>&1 &
alert_pid=$!
trap 'kill "$prom_pid" "$alert_pid" 2>/dev/null || true' EXIT

prom=http://127.0.0.1:19090
alert=http://127.0.0.1:19093
if ! curl -fs --retry 5 --retry-connrefused --max-time 10 "$prom/-/ready" > /dev/null ||
   ! curl -fs --retry 5 --retry-connrefused --max-time 10 "$alert/-/ready" > /dev/null; then
  echo 'Prometheus или Alertmanager недоступны' >&2
  exit 1
fi
query() {
  echo "$1"
  curl -fsS --max-time 10 -G "$prom/api/v1/query" --data-urlencode "query=$2"
  echo
}

{
  query 'Доступность реплик (1 — доступна):' 'up{job="telemetry"}'
  query 'Число обработанных событий:' 'sum(telemetry_events_total)'
  query 'Число аномалий:' 'sum(telemetry_anomalies_total)'
  query 'Срабатывание правила за последние 3 часа (1 — да, 0 — нет):' 'max(max_over_time(ALERTS{alertname="TelemetryAnomalyBurst",alertstate="firing"}[3h])) or vector(0)'
  echo 'Подключение Prometheus к Alertmanager:'
  curl -fsS "$prom/api/v1/alertmanagers"
  echo
  echo 'Активные оповещения Alertmanager:'
  curl -fsS --max-time 10 "$alert/api/v2/alerts"
  echo
} | tee "$run-result.log"
