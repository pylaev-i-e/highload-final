package main

import (
	"math"
	"time"
)

const windowSize = 50

type metric struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

type statistics struct {
	Average float64  `json:"average"`
	Sigma   float64  `json:"sigma"`
	ZScore  *float64 `json:"z_score"`
	Anomaly bool     `json:"anomaly"`
}

type analysis struct {
	Metric  metric     `json:"metric"`
	Samples int        `json:"samples"`
	Ready   bool       `json:"ready"`
	CPU     statistics `json:"cpu"`
	RPS     statistics `json:"rps"`
}

func summarize(values []float64, value float64) statistics {
	if len(values) == 0 {
		return statistics{}
	}
	var sum float64
	allEqual := true
	for _, v := range values {
		sum += v
		if v != values[0] {
			allEqual = false
		}
	}
	average := sum / float64(len(values))
	if allEqual {
		average = values[0]
	}
	var variance float64
	for _, v := range values {
		diff := v - average
		variance += diff * diff
	}
	result := statistics{Average: average, Sigma: math.Sqrt(variance / float64(len(values)))}
	if len(values) != windowSize {
		return result
	}
	if result.Sigma == 0 {
		result.Anomaly = value != average
		return result
	}
	score := (value - average) / result.Sigma
	result.ZScore = &score
	result.Anomaly = math.Abs(score) > 2
	return result
}

func analyze(history []metric) analysis {
	if len(history) == 0 {
		return analysis{}
	}
	n := min(len(history)-1, windowSize)
	var cpu, rps [windowSize]float64
	for i, point := range history[1 : n+1] {
		cpu[i] = point.CPU
		rps[i] = point.RPS
	}
	latest := history[0]
	return analysis{
		Metric: latest, Samples: n, Ready: n == windowSize,
		CPU: summarize(cpu[:n], latest.CPU), RPS: summarize(rps[:n], latest.RPS),
	}
}
