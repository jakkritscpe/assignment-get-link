import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate } from 'k6/metrics';

const cacheHits   = new Counter('cache_hits');
const cacheMisses = new Counter('cache_misses');
const errorRate   = new Rate('errors');

export let options = {
  stages: [
    { duration: '10s', target: 20 },
    { duration: '1m',  target: 20 },  // steady load — same users → should hit cache
    { duration: '10s', target: 0 },
  ],
  thresholds: {
    http_req_duration:  ['p(95)<300'],  // cached responses should be fast
    http_req_failed:    ['rate<0.05'],
  },
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

// small user pool to maximise cache hits
const USER_POOL = [1, 2, 3, 4, 5];

export default function () {
  const userId = USER_POOL[Math.floor(Math.random() * USER_POOL.length)];

  const res = http.get(`${BASE_URL}/users/${userId}/recommendations?limit=10`);

  const ok = check(res, {
    'status is 200': (r) => r.status === 200,
  });

  if (ok) {
    const body = JSON.parse(res.body);
    if (body.metadata?.cache_hit) {
      cacheHits.add(1);
    } else {
      cacheMisses.add(1);
    }
  }

  errorRate.add(!ok);
  sleep(0.1);
}

export function handleSummary(data) {
  const hits   = data.metrics.cache_hits?.values?.count   || 0;
  const misses = data.metrics.cache_misses?.values?.count || 0;
  const total  = hits + misses;
  const ratio  = total > 0 ? ((hits / total) * 100).toFixed(1) : '0.0';

  console.log(`\n=== Cache Effectiveness ===`);
  console.log(`Cache Hits:   ${hits}`);
  console.log(`Cache Misses: ${misses}`);
  console.log(`Hit Rate:     ${ratio}%`);

  return {};
}
