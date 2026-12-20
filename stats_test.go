package main

import (
	"math"
	"math/rand"
	"testing"
)

func TestWindowUsesPreviousFifty(t *testing.T) {
	history := make([]metric, 52)
	history[0] = metric{CPU: 90, RPS: 900}
	for i := 1; i <= 50; i++ {
		history[i] = metric{CPU: 40, RPS: 500}
	}
	history[51] = metric{CPU: 0, RPS: 1}
	result := analyze(history)
	if !result.Ready || result.Samples != 50 || result.CPU.Average != 40 ||
		result.RPS.Average != 500 || !result.CPU.Anomaly || result.CPU.ZScore != nil {
		t.Fatalf("Неверный результат анализа: %+v", result)
	}
	warmup := analyze(history[:50])
	if warmup.Ready || warmup.CPU.Anomaly {
		t.Fatalf("Неверный результат до заполнения окна: %+v", warmup)
	}
}

func TestTwoSigmaThreshold(t *testing.T) {
	values := make([]float64, windowSize)
	for i := range values {
		values[i] = float64(i % 2)
	}
	if summarize(values, 1.5).Anomaly || !summarize(values, -0.505).Anomaly {
		t.Fatal("Порог должен быть строго больше двух стандартных отклонений в обе стороны")
	}
}

func TestConstantWindow(t *testing.T) {
	values := make([]float64, windowSize)
	for i := range values {
		values[i] = 0.1
	}
	if summarize(values, 0.1).Anomaly || !summarize(values, 0.2).Anomaly {
		t.Fatal("Неверная обработка постоянных значений")
	}
}

func TestSyntheticData(t *testing.T) {
	random := rand.New(rand.NewSource(42))
	history := make([]metric, windowSize+1)
	tp, tn, fp, fn := 0, 0, 0, 0
	forecastOK, normalCount := 0, 0
	for i := 0; i < 10_050; i++ {
		copy(history[1:], history)
		injected := i >= 50 && (i-50)%100 == 99
		cpu, rps := 50+2*random.NormFloat64(), 500+20*random.NormFloat64()
		if injected {
			cpu += 25
			rps += 250
		}
		history[0] = metric{CPU: cpu, RPS: rps}
		if i < 50 {
			continue
		}
		result := analyze(history)
		detected := result.CPU.Anomaly || result.RPS.Anomaly
		switch {
		case injected && detected:
			tp++
		case injected:
			fn++
		case detected:
			fp++
		default:
			tn++
		}
		if !injected {
			normalCount++
			if math.Abs(result.CPU.Average-cpu) <= 5 && math.Abs(result.RPS.Average-rps) <= 50 {
				forecastOK++
			}
		}
	}
	accuracy := float64(tp+tn) / float64(tp+tn+fp+fn)
	falsePositive := float64(fp) / float64(fp+tn)
	forecast := float64(forecastOK) / float64(normalCount)
	t.Logf("Элементов: %d, TP=%d, TN=%d, FP=%d, FN=%d", tp+tn+fp+fn, tp, tn, fp, fn)
	t.Logf("Точность детекции: %.2f%%, ложные срабатывания: %.2f%%, точность прогноза: %.2f%%", accuracy*100, falsePositive*100, forecast*100)
	if accuracy <= .70 || falsePositive >= .10 || forecast <= .70 {
		t.Fail()
	}
}
