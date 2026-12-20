package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	historyKey = "{telemetry}:history"
	versionKey = "{telemetry}:version"
	cacheKey   = "{telemetry}:analysis"
)

var appendMetric = redis.NewScript(`
redis.call('LPUSH', KEYS[1], ARGV[1])
redis.call('LTRIM', KEYS[1], 0, ARGV[2])
redis.call('INCR', KEYS[2])
redis.call('DEL', KEYS[3])
return redis.call('LRANGE', KEYS[1], 0, -1)
`)

var readAnalysis = redis.NewScript(`
if ARGV[1] == '1' then
    local cached = redis.call('GET', KEYS[3])
    if cached then return {cached} end
end
local version = redis.call('GET', KEYS[2])
if not version then return {} end
local history = redis.call('LRANGE', KEYS[1], 0, -1)
table.insert(history, 1, version)
return history
`)

var cacheAnalysis = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
    return redis.call('SET', KEYS[2], ARGV[2], 'EX', 30)
end
return 0
`)

type store struct {
	client       *redis.Client
	cacheEnabled bool
}

func (s store) add(ctx context.Context, point metric) ([]metric, error) {
	data, err := json.Marshal(point)
	if err != nil {
		return nil, err
	}
	rows, err := appendMetric.Run(ctx, s.client, []string{historyKey, versionKey, cacheKey}, data, windowSize).StringSlice()
	if err != nil {
		return nil, err
	}
	return decodeHistory(rows)
}

func (s store) latest(ctx context.Context) ([]byte, string, []metric, error) {
	enabled := "0"
	if s.cacheEnabled {
		enabled = "1"
	}
	rows, err := readAnalysis.Run(ctx, s.client, []string{historyKey, versionKey, cacheKey}, enabled).StringSlice()
	if err != nil || len(rows) == 0 {
		return nil, "", nil, err
	}
	if len(rows) == 1 {
		return []byte(rows[0]), "", nil, nil
	}
	history, err := decodeHistory(rows[1:])
	return nil, rows[0], history, err
}

func decodeHistory(rows []string) ([]metric, error) {
	history := make([]metric, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row), &history[i]); err != nil {
			return nil, err
		}
	}
	return history, nil
}

func newRedis(address, password string) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr: address, Password: password, PoolSize: 64, MinIdleConns: 4,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	})
}
