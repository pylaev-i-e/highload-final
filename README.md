# Обработка метрик нагрузки на Go

Сервис принимает метрики CPU и RPS, рассчитывает среднее по 50 предыдущим событиям и определяет аномалии при |z-score| > 2. История и кэш результатов хранятся в Redis.

## Запуск

Для запуска нужны Go 1.22+, Docker, Minikube и Helm. Команды выполнять из папки проекта.

```bash
go test -v ./...
bash scripts/start-cluster.sh
bash scripts/deploy.sh
```

Minikube запускается с 4 CPU и 4 ГБ памяти.

## API

```bash
minikube -p final kubectl -- -n ingress-nginx port-forward svc/ingress-nginx-controller 8080:80
```

В другом терминале:

```bash
curl -i http://localhost:8080/metrics -H 'Content-Type: application/json' -d '{"timestamp":"2026-12-19T10:00:00Z","cpu":50,"rps":500}'
curl http://localhost:8080/analyze
curl http://localhost:8080/metrics
```

- `POST /metrics` — добавить измерение.
- `GET /analyze` — получить результат анализа. Первые 50 событий заполняют окно.
- `GET /metrics` — метрики Prometheus.
- `GET /health`, `GET /ready` — проверка состояния приложения внутри кластера.

## Мониторинг

```bash
minikube -p final kubectl -- -n highload-final port-forward svc/telemetry-grafana 3000:80
```

Grafana доступна по адресу http://localhost:3000. Логин `admin`, пароль на macOS:

```bash
minikube -p final kubectl -- -n highload-final get secret telemetry-grafana -o jsonpath='{.data.admin-password}' | base64 -D
```

## Тестирование

```bash
bash scripts/smoke.sh
bash scripts/check-monitoring.sh
bash scripts/load.sh 500 5m
bash scripts/load.sh 1000 3m
```

Скрипт нагрузки запускает k6 внутри кластера. Результаты сохраняются в `evidence/`.

Для сравнения кэша используется один и тот же тест чтения `/analyze`:

```bash
bash scripts/load.sh 200 1m read
minikube -p final kubectl -- -n highload-final set env deployment/telemetry CACHE_ENABLED=false
minikube -p final kubectl -- -n highload-final rollout status deployment/telemetry
bash scripts/load.sh 200 1m read
minikube -p final kubectl -- -n highload-final set env deployment/telemetry CACHE_ENABLED-
minikube -p final kubectl -- -n highload-final rollout status deployment/telemetry
```

Профилирование во время нагрузочного теста (port-forward и pprof запускать в разных терминалах):

```bash
minikube -p final kubectl -- -n highload-final port-forward deployment/telemetry 8081:8080
```

```bash
go tool pprof -top 'http://127.0.0.1:8081/debug/pprof/profile?seconds=30'
```
