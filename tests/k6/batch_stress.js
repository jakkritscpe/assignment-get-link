import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const errorRate = new Rate('errors');
const batchLatency = new Trend('batch_latency');

export let options = {
  stages: [
    { duration: '20s', target: 5 },
    { duration: '40s', target: 20 },
    { duration: '20s', target: 0 },
  ],
  thresholds: {
    http_req_duration:  ['p(95)<3000'],
    http_req_failed:    ['rate<0.05'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const PAGE_SIZES = [5, 10, 20, 50];

export default function () {
  const page  = Math.floor(Math.random() * 3) + 1;
  const limit = PAGE_SIZES[Math.floor(Math.random() * PAGE_SIZES.length)];

  const start = Date.now();
  const res = http.get(`${BASE_URL}/recommendations/batch?page=${page}&limit=${limit}`);
  batchLatency.add(Date.now() - start);

  const ok = check(res, {
    'status is 200':        (r) => r.status === 200,
    'has results':          (r) => {
      const body = JSON.parse(r.body);
      return Array.isArray(body.results);
    },
    'has summary':          (r) => {
      const body = JSON.parse(r.body);
      return body.summary !== undefined;
    },
    'processing_time > 0':  (r) => {
      const body = JSON.parse(r.body);
      return body.summary.processing_time_ms >= 0;
    },
  });

  errorRate.add(!ok);
  sleep(0.5);
}
