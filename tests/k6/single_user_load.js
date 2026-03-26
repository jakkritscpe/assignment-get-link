import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const errorRate = new Rate('errors');
const recommendationLatency = new Trend('recommendation_latency');

export let options = {
  stages: [
    { duration: '30s', target: 50 },   // ramp up
    { duration: '1m',  target: 100 },  // hold at 100 rps
    { duration: '30s', target: 0 },    // ramp down
  ],
  thresholds: {
    http_req_duration:          ['p(95)<500'],
    http_req_failed:            ['rate<0.05'],
    recommendation_latency:     ['p(99)<1000'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

export default function () {
  const userId = Math.floor(Math.random() * 20) + 1;
  const limit  = Math.floor(Math.random() * 10) + 1;

  const start = Date.now();
  const res = http.get(`${BASE_URL}/users/${userId}/recommendations?limit=${limit}`);
  recommendationLatency.add(Date.now() - start);

  const ok = check(res, {
    'status is 200':          (r) => r.status === 200,
    'has recommendations':    (r) => {
      const body = JSON.parse(r.body);
      return Array.isArray(body.recommendations);
    },
    'has metadata':           (r) => {
      const body = JSON.parse(r.body);
      return body.metadata !== undefined;
    },
    'cache_hit is boolean':   (r) => {
      const body = JSON.parse(r.body);
      return typeof body.metadata.cache_hit === 'boolean';
    },
  });

  errorRate.add(!ok);
  sleep(0.1);
}
