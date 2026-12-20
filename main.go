package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	requests = promauto.NewCounterVec(prometheus.CounterOpts{Name: "telemetry_http_requests_total", Help: "Число запросов по маршрутам и кодам ответа."}, []string{"endpoint", "code"})
	latency  = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "telemetry_http_request_duration_seconds", Help: "Время обработки HTTP-запросов в секундах.",
		Buckets: []float64{.001, .0025, .005, .01, .02, .035, .05, .075, .1, .25, .5, 1},
	}, []string{"endpoint"})
	events     = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_events_total", Help: "Число обработанных событий."})
	anomalies  = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_anomalies_total", Help: "Число событий с аномалиями CPU или RPS."})
	cacheReads = promauto.NewCounterVec(prometheus.CounterOpts{Name: "telemetry_cache_reads_total", Help: "Попадания и промахи кэша результатов."}, []string{"result"})
)

type job struct {
	history []metric
	reply   chan analysis
	count   bool
}

type service struct {
	store store
	jobs  chan job
}

func (s service) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case work := <-s.jobs:
			result := analyze(work.history)
			if work.count {
				events.Inc()
				if result.CPU.Anomaly || result.RPS.Anomaly {
					anomalies.Inc()
				}
			}
			work.reply <- result
		}
	}
}

func (s service) compute(ctx context.Context, history []metric, count bool) (analysis, error) {
	reply := make(chan analysis, 1)
	select {
	case s.jobs <- job{history: history, reply: reply, count: count}:
	case <-ctx.Done():
		return analysis{}, ctx.Err()
	}
	select {
	case result := <-reply:
		return result, nil
	case <-ctx.Done():
		return analysis{}, ctx.Err()
	}
}

func (s service) ingest(w http.ResponseWriter, r *http.Request) int {
	var input struct {
		Timestamp time.Time `json:"timestamp"`
		CPU       *float64  `json:"cpu"`
		RPS       *float64  `json:"rps"`
	}
	parser := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	parser.DisallowUnknownFields()
	if err := parser.Decode(&input); err != nil || parser.Decode(new(any)) != io.EOF ||
		input.Timestamp.IsZero() || input.CPU == nil || *input.CPU < 0 || *input.CPU > 100 ||
		input.RPS == nil || *input.RPS < 0 || *input.RPS > 1e9 {
		return failure(w, http.StatusBadRequest, "Ожидаются timestamp, cpu (0–100) и rps (0–1e9)")
	}
	history, err := s.store.add(r.Context(), metric{Timestamp: input.Timestamp, CPU: *input.CPU, RPS: *input.RPS})
	if err != nil {
		return failure(w, http.StatusServiceUnavailable, "Хранилище метрик недоступно")
	}
	if _, err = s.compute(r.Context(), history, true); err != nil {
		return failure(w, http.StatusServiceUnavailable, "Анализ недоступен")
	}
	w.WriteHeader(http.StatusAccepted)
	return http.StatusAccepted
}

func (s service) latest(w http.ResponseWriter, r *http.Request) int {
	data, version, history, err := s.store.latest(r.Context())
	if err != nil {
		return failure(w, http.StatusServiceUnavailable, "Хранилище метрик недоступно")
	}
	if data != nil {
		cacheReads.WithLabelValues("hit").Inc()
	} else {
		cacheReads.WithLabelValues("miss").Inc()
		if len(history) == 0 {
			return failure(w, http.StatusNotFound, "Метрики ещё не получены")
		}
		result, err := s.compute(r.Context(), history, false)
		if err != nil {
			return failure(w, http.StatusServiceUnavailable, "Анализ недоступен")
		}
		data, err = json.Marshal(result)
		if err != nil {
			return failure(w, http.StatusInternalServerError, "Не удалось сформировать ответ")
		}
		if s.store.cacheEnabled {
			cacheAnalysis.Run(r.Context(), s.store.client, []string{versionKey, cacheKey}, version, data)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
	return http.StatusOK
}

func failure(w http.ResponseWriter, code int, message string) int {
	http.Error(w, message, code)
	return code
}

func measure(endpoint string, handler func(http.ResponseWriter, *http.Request) int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		code := handler(w, r)
		requests.WithLabelValues(endpoint, strconv.Itoa(code)).Inc()
		latency.WithLabelValues(endpoint).Observe(time.Since(start).Seconds())
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workers, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()
	client := newRedis(env("REDIS_ADDR", "127.0.0.1:6379"), os.Getenv("REDIS_PASSWORD"))
	defer client.Close()
	s := service{store: store{client: client, cacheEnabled: env("CACHE_ENABLED", "true") == "true"}, jobs: make(chan job, 256)}
	for i := 0; i < min(runtime.GOMAXPROCS(0), 8); i++ {
		go s.worker(workers)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /metrics", measure("ingest", s.ingest))
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.Handle("GET /analyze", measure("analyze", s.latest))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer cancel()
		if err := client.Ping(pingCtx).Err(); err != nil {
			failure(w, http.StatusServiceUnavailable, "Redis недоступен")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	if os.Getenv("PPROF_ENABLED") == "true" {
		mux.HandleFunc("GET /debug/pprof/", pprof.Index)
		mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	}
	server := &http.Server{Addr: env("HTTP_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	log.Printf("Сервис запущен, адрес: %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}
