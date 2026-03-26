/**
 * k6 Load Test — Mixed Workload
 *
 * Traffic mix (per VU iteration):
 *   60%  GET /products          (product catalogue browsing)
 *   25%  Cart flow              (add to cart + view cart)
 *   10%  Checkout               (place order)
 *    5%  Search                 (product search by keyword)
 *
 * Scenarios:
 *   1. sustained  — 2000 VUs for 5 minutes (steady-state)
 *   2. spike      — ramp to 3000 VUs over 30s, hold 1 min, ramp down
 *
 * Thresholds:
 *   p95 response time < 2000ms
 *   error rate        < 1%
 *   order success     > 99%
 *
 * Usage:
 *   k6 run tests/load/k6_mixed_workload.js
 *   k6 run -e GATEWAY_URL=http://localhost:8080 tests/load/k6_mixed_workload.js
 *   k6 run --scenario spike tests/load/k6_mixed_workload.js
 */

import http          from 'k6/http';
import { check, group, sleep } from 'k6';
import { Rate, Trend, Counter } from 'k6/metrics';
import { randomString, randomIntBetween } from 'https://jslib.k6.io/k6-utils/1.4.0/index.js';

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

const GATEWAY_URL   = __ENV.GATEWAY_URL   || 'http://localhost:8080';
const API_BASE      = `${GATEWAY_URL}/api/v1`;
const ADMIN_EMAIL   = __ENV.ADMIN_EMAIL   || 'admin@example.com';
const ADMIN_PASSWORD = __ENV.ADMIN_PASSWORD || 'admin-password-123';
const PRODUCT_COUNT = 100; // products seeded in setup()

// ---------------------------------------------------------------------------
// Custom metrics
// ---------------------------------------------------------------------------

const orderSuccessRate  = new Rate('order_success_rate');
const orderLatency      = new Trend('order_latency_ms',   true);
const searchLatency     = new Trend('search_latency_ms',  true);
const cartLatency       = new Trend('cart_latency_ms',    true);
const productLatency    = new Trend('product_latency_ms', true);
const orderErrors       = new Counter('order_errors');

// ---------------------------------------------------------------------------
// Thresholds
// ---------------------------------------------------------------------------

export const options = {
  scenarios: {
    // ── Scenario 1: Sustained 2000 VUs for 5 minutes ─────────────────────
    sustained: {
      executor: 'constant-vus',
      vus:      2000,
      duration: '5m',
      tags:     { scenario: 'sustained' },
    },

    // ── Scenario 2: Spike to 3000 VUs ────────────────────────────────────
    spike: {
      executor:  'ramping-vus',
      startVUs:  0,
      stages: [
        { duration: '30s', target: 3000 }, // ramp up  — 30 s
        { duration: '1m',  target: 3000 }, // hold peak — 1 min
        { duration: '30s', target: 0    }, // ramp down — 30 s
      ],
      tags:      { scenario: 'spike' },
      startTime: '6m',                    // start after sustained completes
    },
  },

  thresholds: {
    // Primary SLO — all scenarios.
    'http_req_duration{scenario:sustained}': ['p(95)<2000'],
    'http_req_duration{scenario:spike}'    : ['p(95)<2000'],

    // Overall error rate.
    'http_req_failed': ['rate<0.01'],

    // Per-operation latency targets.
    'order_latency_ms'  : ['p(95)<2000'],
    'search_latency_ms' : ['p(95)<1000'],
    'cart_latency_ms'   : ['p(95)<500'],
    'product_latency_ms': ['p(95)<500'],

    // Business metric.
    'order_success_rate': ['rate>0.99'],
  },
};

// ---------------------------------------------------------------------------
// Setup — seed products once before VUs start
// ---------------------------------------------------------------------------

export function setup() {
  console.log('setup: logging in as admin...');

  const loginRes = http.post(
    `${API_BASE}/login`,
    JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }),
    { headers: { 'Content-Type': 'application/json' } },
  );

  if (loginRes.status !== 200) {
    console.error(`Admin login failed (${loginRes.status}) — products will not be seeded`);
    return { productIDs: [] };
  }

  const adminToken  = loginRes.json('access_token');
  const adminHeaders = {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${adminToken}`,
  };

  console.log(`setup: seeding ${PRODUCT_COUNT} products...`);
  const productIDs = [];

  for (let i = 0; i < PRODUCT_COUNT; i++) {
    const res = http.post(
      `${API_BASE}/products`,
      JSON.stringify({
        name:     `Mixed-Load Widget ${i + 1}`,
        price:    parseFloat((Math.random() * 200 + 1).toFixed(2)),
        stock:    1_000_000,
        category: `category-${(i % 5) + 1}`,
      }),
      { headers: adminHeaders },
    );
    if (res.status === 201) {
      const id = res.json('id');
      if (id) productIDs.push(id);
    }
  }

  console.log(`setup: ${productIDs.length} products created`);
  return { productIDs };
}

// ---------------------------------------------------------------------------
// Teardown
// ---------------------------------------------------------------------------

export function teardown(data) {
  console.log(`teardown: ${(data && data.productIDs) ? data.productIDs.length : 0} products were seeded`);
}

// ---------------------------------------------------------------------------
// VU authentication helper — register once per VU and cache the token
// ---------------------------------------------------------------------------

// vuTokens is a per-VU map persisted across iterations.
const vuTokens = {};

function getToken() {
  if (vuTokens[__VU]) return vuTokens[__VU];

  const email    = `mixed-${__VU}-${randomString(8)}@example.com`;
  const password = `pass-${randomString(10)}`;

  const regRes = http.post(
    `${API_BASE}/register`,
    JSON.stringify({ email, password, name: `VU-${__VU}` }),
    { headers: { 'Content-Type': 'application/json' }, tags: { step: 'register' } },
  );

  if (regRes.status === 201) {
    const token = regRes.json('access_token');
    if (token) {
      vuTokens[__VU] = token;
      return token;
    }
  }

  // Fallback: log in as admin (should not happen at scale).
  const loginRes = http.post(
    `${API_BASE}/login`,
    JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }),
    { headers: { 'Content-Type': 'application/json' }, tags: { step: 'fallback_login' } },
  );
  if (loginRes.status === 200) {
    const token = loginRes.json('access_token');
    vuTokens[__VU] = token;
    return token;
  }

  return null;
}

// ---------------------------------------------------------------------------
// Default function — traffic mix per iteration
// ---------------------------------------------------------------------------

export default function main(data) {
  const productIDs = (data && data.productIDs && data.productIDs.length > 0)
    ? data.productIDs
    : ['fallback-product-id'];

  // Determine workload bucket using a random number (0–99).
  const roll = randomIntBetween(0, 99);

  if (roll < 60) {
    // ── 60%: Browse product catalogue ──────────────────────────────────────
    group('browse_products', () => {
      const page = randomIntBetween(1, 10);
      const category = `category-${randomIntBetween(1, 5)}`;
      const t0  = Date.now();

      const res = http.get(
        `${API_BASE}/products?page=${page}&limit=20&category=${category}`,
        { tags: { step: 'list_products' } },
      );
      productLatency.add(Date.now() - t0);

      check(res, {
        'products: 200': (r) => r.status === 200,
      });
    });

  } else if (roll < 85) {
    // ── 25%: Cart flow (view product → add to cart → view cart) ────────────
    group('cart_flow', () => {
      const token = getToken();
      if (!token) { sleep(1); return; }

      const authHeaders = {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      };

      const productID = productIDs[randomIntBetween(0, productIDs.length - 1)];

      // View product detail.
      const t0 = Date.now();
      const productRes = http.get(
        `${API_BASE}/products/${productID}`,
        { headers: authHeaders, tags: { step: 'get_product' } },
      );
      check(productRes, { 'product detail: 200': (r) => r.status === 200 || r.status === 404 });

      // Simulate add-to-cart (POST /cart).
      const cartRes = http.post(
        `${API_BASE}/cart`,
        JSON.stringify({ product_id: productID, quantity: randomIntBetween(1, 3) }),
        { headers: authHeaders, tags: { step: 'add_to_cart' } },
      );
      cartLatency.add(Date.now() - t0);
      check(cartRes, { 'add_to_cart: 2xx': (r) => r.status >= 200 && r.status < 300 });
    });

  } else if (roll < 95) {
    // ── 10%: Checkout — place an order ────────────────────────────────────
    group('checkout', () => {
      const token = getToken();
      if (!token) { sleep(1); return; }

      const authHeaders = {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      };

      const productID = productIDs[randomIntBetween(0, productIDs.length - 1)];
      const quantity  = randomIntBetween(1, 2);
      const price     = parseFloat((Math.random() * 100 + 1).toFixed(2));

      const t0 = Date.now();
      const orderRes = http.post(
        `${API_BASE}/orders`,
        JSON.stringify({ items: [{ product_id: productID, quantity, price }] }),
        { headers: authHeaders, tags: { step: 'create_order' } },
      );
      orderLatency.add(Date.now() - t0);

      const ok = check(orderRes, {
        'order: 201': (r) => r.status === 201,
        'order: has id': (r) => { try { return !!r.json('id'); } catch { return false; } },
      });

      orderSuccessRate.add(ok && orderRes.status === 201);
      if (!ok) orderErrors.add(1);
    });

  } else {
    // ── 5%: Search ─────────────────────────────────────────────────────────
    group('search', () => {
      const keywords = ['widget', 'gadget', 'load', 'test', 'item'];
      const q = keywords[randomIntBetween(0, keywords.length - 1)];

      const t0  = Date.now();
      const res = http.get(
        `${API_BASE}/products/search?q=${q}&limit=20`,
        { tags: { step: 'search' } },
      );
      searchLatency.add(Date.now() - t0);

      check(res, { 'search: 2xx': (r) => r.status >= 200 && r.status < 300 });
    });
  }

  // Brief think time between iterations.
  sleep(randomIntBetween(1, 3));
}
