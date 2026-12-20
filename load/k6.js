import http from 'k6/http';
import { check } from 'k6';

const readOnly = __ENV.MODE === 'read';
const rate = Number(__ENV.RATE || 1000);
const duration = __ENV.DURATION || '2m';
export const options = {
  discardResponseBodies: true,
  scenarios: {
    telemetry: {
      executor: 'constant-arrival-rate', rate, timeUnit: '1s', duration,
      preAllocatedVUs: 128, maxVUs: 256, gracefulStop: '5s',
    },
  },
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<50'],
    dropped_iterations: ['count==0'],
    checks: ['rate>0.99'],
  },
};

export default function () {
  const base = __ENV.BASE_URL;
  const response = readOnly
    ? http.get(base + '/analyze')
    : http.post(base + '/metrics', JSON.stringify({
        timestamp: new Date().toISOString(),
        cpu: Math.random() < 0.001 ? 85 : 46 + Math.random() * 8,
        rps: 475 + Math.random() * 50,
      }), { headers: { 'Content-Type': 'application/json' } });
  check(response, { 'Ожидаемый HTTP-статус': r => r.status === (readOnly ? 200 : 202) });
}
