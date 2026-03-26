/**
 * k6 Load Test — Event-Driven E-Commerce: Order Flow
 *
 * Scenarios:
 *   1. sustained  — 500 VUs for 30s (steady-state throughput)
 *   2. spike      — ramp to 2000 VUs over 15s, hold 30s, ramp down 15s
 *   3. stress     — gradual staircase up to 1500 VUs, then tear down
 *
 * Thresholds:
 *   • p95 response time < 2000ms
 *   • Error rate < 1%
 *   • Order creation success rate > 99%
 *
 * Usage:
 *   k6 run tests/load/k6_order_flow.js
 *
 *   Override target URL:
 *   k6 run -e GATEWAY_URL=http://localhost:8080 tests/load/k6_order_flow.js
 *
 *   Run only the spike scenario:
 *   k6 run --scenario spike tests/load/k6_order_flow.js
 */

import http from 'k6/http';
import { check, group, sleep } from 'k6';
import { Rate, Trend, Counter } from 'k6/metrics';
import { randomString, randomIntBetween } from 'https://jslib.k6.io/k6-utils/1.4.0/index.js';

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

const GATEWAY_URL = __ENV.GATEWAY_URL || 'http://localhost:8080';
const API_BASE    = `${GATEWAY_URL}/api/v1`;

// Pre-seeded admin credentials (created during docker-compose init).
const ADMIN_EMAIL    = __ENV.ADMIN_EMAIL    || 'admin@example.com';
const ADMIN_PASSWORD = __ENV.ADMIN_PASSWORD || 'admin-password-123';

// Pre-seeded product IDs (created once before the test run via setup()).
// We use multiple products to reduce contention on a single stock row.
const PRODUCT_COUNT = 50;  // number of products seeded in setup()

// ---------------------------------------------------------------------------
// Custom metrics
// ---------------------------------------------------------------------------

const orderSuccessRate  = new Rate('order_success_rate');
const orderLatency      = new Trend('order_latency_ms', true);
const loginLatency      = new Trend('login_latency_ms', true);
const orderErrorCount   = new Counter('order_errors');
const registrationErrors = new Counter('registration_errors');

// ---------------------------------------------------------------------------
// Thresholds
// ---------------------------------------------------------------------------

export const options = {
  scenarios: {
    // ── Scenario 1: Sustained load ─────────────────────────────────────────
    sustained: {
      executor: 'constant-vus',
      vus: 500,
      duration: '30s',
      tags: { scenario: 'sustained' },
      env: { SCENARIO: 'sustained' },
    },

    // ── Scenario 2: Spike ─────────────────────────────────────────────────
    spike: {
      executor: 'ramping-vus',
      startVUs: 0,
      stages: [
        { duration: '15s', target: 2000 },  // ramp up to 2000 VUs
        { duration: '30s', target: 2000 },  // hold at peak
        { duration: '15s', target: 0   },   // ramp down
      ],
      tags: { scenario: 'spike' },
      env: { SCENARIO: 'spike' },
      startTime: '35s',  // start after sustained scenario
    },

    // ── Scenario 3: Stress (staircase) ────────────────────────────────────
    stress: {
      executor: 'ramping-vus',
      startVUs: 0,
      stages: [
        { duration: '20s', target: 300  },
        { duration: '20s', target: 600  },
        { duration: '20s', target: 900  },
        { duration: '20s', target: 1200 },
        { duration: '20s', target: 1500 },
        { duration: '30s', target: 1500 },  // hold at peak
        { duration: '20s', target: 0    },  // tear down
      ],
      tags: { scenario: 'stress' },
      env: { SCENARIO: 'stress' },
      startTime: '100s', // start after spike scenario
    },
  },

  thresholds: {
    // Primary SLOs.
    'http_req_duration{scenario:sustained}': ['p(95)<2000'],
    'http_req_duration{scenario:spike}'    : ['p(95)<2000'],
    'http_req_duration{scenario:stress}'   : ['p(95)<2000'],

    // Custom metrics.
    'order_latency_ms'  : ['p(95)<2000'],
    'order_success_rate': ['rate>0.99'],
    'http_req_failed'   : ['rate<0.01'],

    // Login should be fast.
    'login_latency_ms': ['p(95)<500'],
  },
};

// ---------------------------------------------------------------------------
// Setup: create admin-owned products once before VUs start.
// ---------------------------------------------------------------------------

export function setup() {
  console.log('Setup: logging in as admin...');

  const loginRes = http.post(
    `${API_BASE}/login`,
    JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }),
    { headers: { 'Content-Type': 'application/json' } },
  );

  if (loginRes.status !== 200) {
    console.error(`Admin login failed: ${loginRes.status} — ${loginRes.body}`);
    return { productIDs: [] };
  }

  const adminToken = loginRes.json('access_token');
  const adminHeaders = {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${adminToken}`,
  };

  console.log(`Setup: seeding ${PRODUCT_COUNT} products...`);
  const productIDs = [];

  for (let i = 0; i < PRODUCT_COUNT; i++) {
    const res = http.post(
      `${API_BASE}/products`,
      JSON.stringify({
        name:     `Load Test Widget ${i + 1}`,
        price:    parseFloat((Math.random() * 100 + 1).toFixed(2)),
        stock:    100000, // large enough to sustain the test
        category: 'load-test',
      }),
      { headers: adminHeaders },
    );

    if (res.status === 201) {
      const id = res.json('id');
      if (id) productIDs.push(id);
    } else {
      console.warn(`Seed product ${i}: status ${res.status}`);
    }
  }

  console.log(`Setup complete. ${productIDs.length} products created.`);
  return { productIDs };
}

// ---------------------------------------------------------------------------
// Teardown: log summary stats.
// ---------------------------------------------------------------------------

export function teardown(data) {
  console.log(`Teardown: ${data.productIDs.length} products were seeded.`);
}

// ---------------------------------------------------------------------------
// Default function: executed by every VU iteration.
// ---------------------------------------------------------------------------

export default function main(data) {
  const productIDs = data && data.productIDs && data.productIDs.length > 0
    ? data.productIDs
    : ['fallback-product-id'];

  // ── Step 1: Register a unique user ──────────────────────────────────────
  let accessToken;

  group('user_registration_and_login', () => {
    const email = `loadtest-${randomString(12)}@example.com`;
    const password = `pass-${randomString(8)}`;

    const regRes = http.post(
      `${API_BASE}/register`,
      JSON.stringify({ email, password, name: `Load VU ${__VU}` }),
      { headers: { 'Content-Type': 'application/json' }, tags: { step: 'register' } },
    );

    const regOk = check(regRes, {
      'register: status 201': (r) => r.status === 201,
      'register: has access_token': (r) => {
        try { return !!r.json('access_token'); } catch { return false; }
      },
    });

    if (!regOk || regRes.status !== 201) {
      registrationErrors.add(1);
      // Fall back to login with a pre-seeded user if available.
      const loginStart = Date.now();
      const loginRes = http.post(
        `${API_BASE}/login`,
        JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }),
        { headers: { 'Content-Type': 'application/json' }, tags: { step: 'login_fallback' } },
      );
      loginLatency.add(Date.now() - loginStart);

      if (loginRes.status === 200) {
        accessToken = loginRes.json('access_token');
      }
      return;
    }

    accessToken = regRes.json('access_token');
  });

  if (!accessToken) {
    sleep(1);
    return;
  }

  const authHeaders = {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${accessToken}`,
  };

  // ── Step 2: Place an order ───────────────────────────────────────────────
  group('place_order', () => {
    // Pick a random product from the seeded list.
    const productID = productIDs[randomIntBetween(0, productIDs.length - 1)];
    const quantity  = randomIntBetween(1, 3);
    const price     = parseFloat((Math.random() * 50 + 1).toFixed(2));

    const orderStart = Date.now();
    const orderRes = http.post(
      `${API_BASE}/orders`,
      JSON.stringify({
        items: [{ product_id: productID, quantity, price }],
      }),
      { headers: authHeaders, tags: { step: 'create_order' } },
    );
    const orderDuration = Date.now() - orderStart;
    orderLatency.add(orderDuration);

    const orderOk = check(orderRes, {
      'order: status 201': (r) => r.status === 201,
      'order: has id': (r) => {
        try { return !!r.json('id'); } catch { return false; }
      },
      'order: status is PENDING': (r) => {
        try { return r.json('status') === 'PENDING'; } catch { return false; }
      },
    });

    orderSuccessRate.add(orderOk && orderRes.status === 201);
    if (!orderOk) {
      orderErrorCount.add(1);
      return;
    }

    const orderID = orderRes.json('id');

    // ── Step 3: Poll order status (brief, not blocking VU throughput) ──────
    group('poll_order_status', () => {
      // Poll up to 3 times with 1s sleep between attempts.
      for (let attempt = 0; attempt < 3; attempt++) {
        sleep(1);
        const getRes = http.get(
          `${API_BASE}/orders/${orderID}`,
          { headers: authHeaders, tags: { step: 'get_order' } },
        );
        check(getRes, {
          'get_order: status 200': (r) => r.status === 200,
        });
        if (getRes.status === 200) {
          try {
            const body = getRes.json();
            const orderStatus = (body.order && body.order.status) || body.status;
            if (orderStatus === 'CONFIRMED' || orderStatus === 'CANCELLED') {
              break; // saga resolved
            }
          } catch (_) { /* ignore parse errors */ }
        }
      }
    });
  });

  // ── Step 4: Brief think time between iterations ──────────────────────────
  sleep(randomIntBetween(1, 3));
}

// ---------------------------------------------------------------------------
// Scenario: read-only product browsing (used as background noise)
// ---------------------------------------------------------------------------

export function browseProducts() {
  group('browse_products', () => {
    const page = randomIntBetween(1, 5);
    const res = http.get(
      `${API_BASE}/products?page=${page}&page_size=20&category=load-test`,
      { tags: { step: 'list_products' } },
    );
    check(res, {
      'list_products: status 200': (r) => r.status === 200,
    });
  });
  sleep(randomIntBetween(1, 2));
}
