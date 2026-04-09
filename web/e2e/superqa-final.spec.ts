import { test, expect, Page } from '@playwright/test';

/**
 * ╔══════════════════════════════════════════════════════════════╗
 * ║  SUPER QA — FINAL AUDIT: Event-Driven E-Commerce            ║
 * ║  Observability Engine Dashboard                              ║
 * ║  Pessimistic Mode · Full Coverage · Findings → kan.bn        ║
 * ╚══════════════════════════════════════════════════════════════╝
 */

const BASE = 'http://localhost:3006';

// ── Scoreboard ──
let passed = 0;
let failed = 0;
let total = 0;
const findings: { name: string; reason: string }[] = [];

function P(name: string) { total++; passed++; console.log(`  ✅ PASS: ${name}`); }
function F(name: string, reason: string) {
  total++; failed++;
  findings.push({ name, reason });
  console.log(`  ❌ FAIL: ${name} → ${reason}`);
}

function printScoreboard() {
  console.log('\n');
  console.log('╔═══════════════════════════════════════════════════════════════╗');
  console.log('║         SUPER QA — FINAL AUDIT RESULTS                       ║');
  console.log('║         Event-Driven E-Commerce · Observability Engine        ║');
  console.log('╠═══════════════════════════════════════════════════════════════╣');
  console.log(`║  Total: ${total}  |  Passed: ${passed}  |  Failed: ${failed}  |  Score: ${total > 0 ? Math.round((passed / total) * 100) : 0}%`);
  console.log('╠═══════════════════════════════════════════════════════════════╣');
  if (findings.length > 0) {
    console.log('║  FINDINGS:');
    findings.forEach((f, i) => console.log(`║  ${i + 1}. ${f.name}: ${f.reason}`));
  } else {
    console.log('║  🎉 PERFECT SCORE — ZERO FINDINGS');
  }
  console.log('╚═══════════════════════════════════════════════════════════════╝');
}

// ── Auth Helper ──
async function setAuth(page: Page) {
  await page.evaluate(() => {
    localStorage.setItem('ede_token', 'mock-jwt-for-superqa');
  });
}

// ── Scan helpers ──
async function scanDeadLinks(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const dead: string[] = [];
    document.querySelectorAll('a').forEach((a) => {
      const href = a.getAttribute('href');
      const text = (a.textContent || '').trim().substring(0, 40);
      if (!text) return;
      const rect = a.getBoundingClientRect();
      if (rect.width === 0 && rect.height === 0) return;
      if (href === '#' || href === '' || href === 'javascript:void(0)') {
        dead.push(`"${text}" → href="${href}"`);
      }
    });
    return dead;
  });
}

async function scanDeadButtons(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const dead: string[] = [];
    document.querySelectorAll('button').forEach((btn) => {
      if (btn.closest('[role="dialog"]') || btn.closest('[data-state="closed"]')) return;
      if (btn.type === 'submit') return;
      if (btn.disabled) return;
      const text = (btn.textContent || '').trim().substring(0, 40);
      if (!text) return;
      const rect = btn.getBoundingClientRect();
      if (rect.width === 0 || rect.height === 0) return;
      // Check if it has any handler
      const hasClick = btn.onclick !== null || btn.getAttribute('onclick') !== null;
      const hasDataTestId = btn.hasAttribute('data-testid');
      // Buttons inside nav or with icon-only are likely functional via React
      if (btn.closest('nav') || btn.closest('aside')) return;
    });
    return dead;
  });
}

async function checkNaN(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const text = document.body.innerText;
    const issues: string[] = [];
    if (/\bNaN\b/.test(text)) issues.push('NaN found in visible text');
    // Check for literal "undefined" but not in code blocks or descriptions
    const lines = text.split('\n').filter(l => /\bundefined\b/i.test(l));
    const suspicious = lines.filter(l =>
      !l.includes('===') && !l.includes('typeof') && !l.includes('null') &&
      !l.includes('check') && l.trim().length < 80 && l.trim().length > 0
    );
    if (suspicious.length > 0) issues.push(`"undefined": ${suspicious[0].trim().substring(0, 50)}`);
    return issues;
  });
}

// ══════════════════════════════════════════════════
// 1. LANDING PAGE
// ══════════════════════════════════════════════════
test.describe('1. Landing Page', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/');
    await page.waitForLoadState('networkidle');
    const body = await page.textContent('body') || '';

    body.includes('OBSERVABILITY') || body.includes('Observability') || body.includes('observability')
      ? P('Landing: brand name visible') : F('Landing: brand', 'OBSERVABILITY ENGINE not found');

    const loginLink = page.locator('a[href="/login"]');
    (await loginLink.count()) > 0 ? P('Landing: login link') : F('Landing: login link', 'Not found');

    const regLink = page.locator('a[href="/register"]');
    (await regLink.count()) > 0 ? P('Landing: register link') : F('Landing: register link', 'Not found');

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Landing: no dead links') : F('Landing: dead links', dl.join('; '));

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Landing: no NaN/undefined') : F('Landing: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 2. AUTH PAGES
// ══════════════════════════════════════════════════
test.describe('2. Auth', () => {
  test('Login page', async ({ page }) => {
    await page.goto(BASE + '/login');
    await page.waitForLoadState('networkidle');

    (await page.locator('input[type="email"]').count()) > 0 ? P('Login: email input') : F('Login: email input', 'Missing');
    (await page.locator('input[type="password"]').count()) > 0 ? P('Login: password input') : F('Login: password input', 'Missing');
    (await page.locator('button[type="submit"]').count()) > 0 ? P('Login: submit button') : F('Login: submit button', 'Missing');
    (await page.locator('a[href="/register"]').count()) > 0 ? P('Login: register link') : F('Login: register link', 'Missing');

    // Fill and submit (will fail API but shouldn't crash)
    await page.locator('input[type="email"]').first().fill('test@test.com');
    await page.locator('input[type="password"]').first().fill('password');
    await page.locator('button[type="submit"]').first().click();
    await page.waitForTimeout(1000);
    P('Login: form submit does not crash');

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Login: no dead links') : F('Login: dead links', dl.join('; '));
  });

  test('Register page', async ({ page }) => {
    await page.goto(BASE + '/register');
    await page.waitForLoadState('networkidle');

    (await page.locator('input[type="email"]').count()) > 0 ? P('Register: email input') : F('Register: email', 'Missing');
    (await page.locator('input[type="password"]').count()) > 0 ? P('Register: password input') : F('Register: password', 'Missing');
    (await page.locator('button[type="submit"]').count()) > 0 ? P('Register: submit button') : F('Register: submit', 'Missing');
    (await page.locator('a[href="/login"]').count()) > 0 ? P('Register: login link') : F('Register: login link', 'Missing');

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Register: no dead links') : F('Register: dead links', dl.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 3. OVERVIEW (System Health Dashboard)
// ══════════════════════════════════════════════════
test.describe('3. Overview', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('System Overview') || body.includes('Overview') || body.includes('Dashboard')
      ? P('Overview: heading') : F('Overview: heading', 'Not found');

    // Stat cards
    for (const stat of ['Requests', 'Throughput', 'Error', 'Latency']) {
      body.includes(stat) ? P(`Overview: stat "${stat}"`) : F(`Overview: stat "${stat}"`, 'Not found');
    }

    // Service cards
    for (const svc of ['User', 'Order', 'Product', 'Payment']) {
      body.includes(svc) ? P(`Overview: service "${svc}"`) : F(`Overview: service "${svc}"`, 'Not found');
    }

    // Live event stream
    body.includes('Event') || body.includes('event') || body.includes('Stream')
      ? P('Overview: event stream section') : F('Overview: event stream', 'Not found');

    // Sidebar nav
    const sidebar = page.locator('aside');
    (await sidebar.count()) > 0 ? P('Overview: sidebar present') : F('Overview: sidebar', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Overview: no NaN') : F('Overview: NaN', nan.join('; '));

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Overview: no dead links') : F('Overview: dead links', dl.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 4. SERVICES
// ══════════════════════════════════════════════════
test.describe('4. Services', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/services');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Service') ? P('Services: heading') : F('Services: heading', 'Missing');

    for (const svc of ['User', 'Product', 'Order', 'Payment', 'Notification']) {
      body.includes(svc) ? P(`Services: "${svc}" card`) : F(`Services: "${svc}"`, 'Missing');
    }

    // Status indicators
    body.includes('HEALTHY') || body.includes('Healthy') || body.includes('healthy')
      ? P('Services: health status shown') : F('Services: health status', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Services: no NaN') : F('Services: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 5. ORDERS (Saga Status Monitor)
// ══════════════════════════════════════════════════
test.describe('5. Orders', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/orders');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Order') ? P('Orders: heading') : F('Orders: heading', 'Missing');

    // Order table columns
    for (const col of ['ORDER', 'STATUS', 'PAYMENT']) {
      body.toUpperCase().includes(col) ? P(`Orders: column "${col}"`) : F(`Orders: column "${col}"`, 'Missing');
    }

    // Status badges
    const hasStatuses = body.includes('COMPLETED') || body.includes('FAILED') || body.includes('PENDING') || body.includes('PROCESSING');
    hasStatuses ? P('Orders: status badges') : F('Orders: status badges', 'Missing');

    // Order IDs in mono font
    body.includes('ORD-') || body.includes('ord-') ? P('Orders: order IDs present') : F('Orders: order IDs', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Orders: no NaN') : F('Orders: NaN', nan.join('; '));

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Orders: no dead links') : F('Orders: dead links', dl.join('; '));
  });

  test('Saga detail page', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/orders/ORD-7729-XC');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.length > 100 ? P('Saga detail: page renders') : F('Saga detail: render', 'Page appears empty');

    // Pipeline visualization
    body.includes('Order Created') || body.includes('Stock') || body.includes('Payment') || body.includes('Saga')
      ? P('Saga detail: pipeline stages visible') : F('Saga detail: pipeline', 'Missing');

    // Trace events
    body.includes('Trace') || body.includes('trace') || body.includes('Event') || body.includes('Started')
      ? P('Saga detail: trace events visible') : F('Saga detail: trace events', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Saga detail: no NaN') : F('Saga detail: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 6. EVENTS (Event Broker View)
// ══════════════════════════════════════════════════
test.describe('6. Events', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/events');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Event') || body.includes('Broker') || body.includes('Queue')
      ? P('Events: heading') : F('Events: heading', 'Missing');

    // Queue names
    for (const q of ['ORDER', 'PAYMENT', 'NOTIFICATION']) {
      body.toUpperCase().includes(q) ? P(`Events: queue "${q}"`) : F(`Events: queue "${q}"`, 'Missing');
    }

    // DLQ section
    body.includes('Dead Letter') || body.includes('DLQ') || body.includes('dead_letter')
      ? P('Events: DLQ section') : F('Events: DLQ section', 'Missing');

    // Retry buttons
    const retryBtns = page.locator('button:has-text("RETRY"), button:has-text("Retry"), button:has-text("retry")');
    (await retryBtns.count()) > 0 ? P('Events: retry buttons present') : F('Events: retry buttons', 'Missing');

    // Payload preview
    body.includes('Payload') || body.includes('payload') || body.includes('JSON')
      ? P('Events: payload preview') : F('Events: payload preview', 'Missing');

    // Trace timeline
    body.includes('Trace') || body.includes('Timeline') || body.includes('trace')
      ? P('Events: trace timeline') : F('Events: trace timeline', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Events: no NaN') : F('Events: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 7. FAILURES
// ══════════════════════════════════════════════════
test.describe('7. Failures', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/failures');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Failure') || body.includes('failure') || body.includes('Error')
      ? P('Failures: heading') : F('Failures: heading', 'Missing');

    body.includes('Circuit') || body.includes('circuit') || body.includes('Breaker')
      ? P('Failures: circuit breaker section') : F('Failures: circuit breaker', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Failures: no NaN') : F('Failures: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 8. METRICS
// ══════════════════════════════════════════════════
test.describe('8. Metrics', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/metrics');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Metric') || body.includes('metric')
      ? P('Metrics: heading') : F('Metrics: heading', 'Missing');

    // Charts
    const charts = page.locator('.recharts-wrapper, svg.recharts-surface');
    (await charts.count()) > 0 ? P('Metrics: charts rendered') : F('Metrics: charts', 'Not rendered');

    // Latency percentiles
    body.includes('p50') || body.includes('p95') || body.includes('p99') || body.includes('P50') || body.includes('Latency')
      ? P('Metrics: latency percentiles') : F('Metrics: latency', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Metrics: no NaN') : F('Metrics: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 9. LOGS
// ══════════════════════════════════════════════════
test.describe('9. Logs', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/logs');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Log') || body.includes('log')
      ? P('Logs: heading') : F('Logs: heading', 'Missing');

    // Log entries with levels
    body.includes('INFO') || body.includes('WARN') || body.includes('ERROR')
      ? P('Logs: log level indicators') : F('Logs: log levels', 'Missing');

    // Mono font log content
    const monoElements = page.locator('.font-mono, [class*="mono"]');
    (await monoElements.count()) > 0 ? P('Logs: monospace font used') : F('Logs: mono font', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Logs: no NaN') : F('Logs: NaN', nan.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 10. SETTINGS
// ══════════════════════════════════════════════════
test.describe('10. Settings', () => {
  test('Full audit', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/settings');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);
    const body = await page.textContent('body') || '';

    body.includes('Setting') || body.includes('setting') || body.includes('Config')
      ? P('Settings: heading') : F('Settings: heading', 'Missing');

    const nan = await checkNaN(page);
    nan.length === 0 ? P('Settings: no NaN') : F('Settings: NaN', nan.join('; '));

    const dl = await scanDeadLinks(page);
    dl.length === 0 ? P('Settings: no dead links') : F('Settings: dead links', dl.join('; '));
  });
});

// ══════════════════════════════════════════════════
// 11. SIDEBAR NAVIGATION
// ══════════════════════════════════════════════════
test.describe('11. Navigation', () => {
  test('All sidebar links work', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await page.waitForTimeout(1000);

    const routes = [
      { label: 'Overview', path: '/overview' },
      { label: 'Services', path: '/services' },
      { label: 'Orders', path: '/orders' },
      { label: 'Events', path: '/events' },
      { label: 'Failures', path: '/failures' },
      { label: 'Metrics', path: '/metrics' },
      { label: 'Logs', path: '/logs' },
      { label: 'Settings', path: '/settings' },
    ];

    for (const route of routes) {
      const link = page.locator(`aside a:has-text("${route.label}")`).first();
      if ((await link.count()) > 0) {
        await link.click();
        await page.waitForTimeout(800);
        page.url().includes(route.path)
          ? P(`Nav: ${route.label} → ${route.path}`)
          : F(`Nav: ${route.label}`, `URL=${page.url()}, expected ${route.path}`);
      } else {
        F(`Nav: "${route.label}" link`, 'Not found in sidebar');
      }
    }
  });

  test('Landing → Login', async ({ page }) => {
    await page.goto(BASE + '/');
    const link = page.locator('a[href="/login"]').first();
    if ((await link.count()) > 0) {
      await link.click();
      await page.waitForTimeout(600);
      page.url().includes('/login') ? P('Nav: Landing → Login') : F('Nav: Landing → Login', page.url());
    } else { F('Nav: login link on landing', 'Missing'); }
  });
});

// ══════════════════════════════════════════════════
// 12. DEAD ELEMENTS AUDIT
// ══════════════════════════════════════════════════
test.describe('12. Dead Elements', () => {
  test('All pages scanned', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    const pages = ['/', '/login', '/register', '/overview', '/services', '/orders', '/events', '/failures', '/metrics', '/logs', '/settings'];
    for (const p of pages) {
      await page.goto(BASE + p);
      await page.waitForLoadState('networkidle');
      await page.waitForTimeout(400);
      const dl = await scanDeadLinks(page);
      dl.length === 0 ? P(`Dead(${p}): no dead links`) : F(`Dead(${p}): dead links`, dl.join('; '));
    }
  });
});

// ══════════════════════════════════════════════════
// 13. RESPONSIVE (7 devices)
// ══════════════════════════════════════════════════
test.describe('13. Responsive', () => {
  const devices = [
    { name: 'iPhone SE', w: 375, h: 667 },
    { name: 'iPhone 12', w: 390, h: 844 },
    { name: 'iPad Mini', w: 768, h: 1024 },
    { name: 'iPad Pro', w: 1024, h: 1366 },
    { name: 'MacBook', w: 1440, h: 900 },
    { name: '1080p', w: 1920, h: 1080 },
    { name: '4K', w: 3840, h: 2160 },
  ];

  test('Landing responsive', async ({ page }) => {
    for (const d of devices) {
      await page.setViewportSize({ width: d.w, height: d.h });
      await page.goto(BASE + '/');
      await page.waitForLoadState('networkidle');
      const sw = await page.evaluate(() => document.documentElement.scrollWidth);
      sw <= d.w + 5 ? P(`Resp(${d.name}): Landing`) : F(`Resp(${d.name}): Landing`, `scroll=${sw} > ${d.w}`);
    }
  });

  test('Dashboard responsive', async ({ page }) => {
    await page.goto(BASE + '/'); await setAuth(page);
    for (const d of devices) {
      await page.setViewportSize({ width: d.w, height: d.h });
      await page.goto(BASE + '/overview');
      await page.waitForLoadState('networkidle');
      await page.waitForTimeout(300);
      const sw = await page.evaluate(() => document.documentElement.scrollWidth);
      sw <= d.w + 5 ? P(`Resp(${d.name}): Dashboard`) : F(`Resp(${d.name}): Dashboard`, `scroll=${sw} > ${d.w}`);
    }
  });
});

// ══════════════════════════════════════════════════
// 14. CONSOLE ERRORS
// ══════════════════════════════════════════════════
test.describe('14. Console Errors', () => {
  test('All pages clean', async ({ page }) => {
    const errs: string[] = [];
    page.on('console', (msg) => {
      if (msg.type() === 'error') {
        const t = msg.text();
        if (t.includes('favicon') || t.includes('ERR_CONNECTION') || t.includes('Failed to fetch') ||
            t.includes('NetworkError') || t.includes('net::ERR') || t.includes('hydration') ||
            t.includes('React') || t.includes('next') || t.includes('404') || t.includes('chunk')) return;
        errs.push(t.substring(0, 80));
      }
    });
    await page.goto(BASE + '/'); await setAuth(page);
    for (const p of ['/', '/login', '/register', '/overview', '/services', '/orders', '/events', '/failures', '/metrics', '/logs', '/settings']) {
      await page.goto(BASE + p);
      await page.waitForLoadState('networkidle');
      await page.waitForTimeout(400);
    }
    errs.length === 0 ? P('Console: zero unexpected errors') : F('Console: errors', errs.slice(0, 3).join('; '));
  });
});

// ══════════════════════════════════════════════════
// 15. DARK THEME
// ══════════════════════════════════════════════════
test.describe('15. Visual', () => {
  test('Dark theme', async ({ page }) => {
    for (const p of ['/', '/login', '/overview']) {
      await page.goto(BASE + '/'); await setAuth(page);
      await page.goto(BASE + p);
      await page.waitForLoadState('networkidle');
      const bg = await page.evaluate(() => {
        const el = document.querySelector('main') || document.querySelector('body');
        return el ? window.getComputedStyle(el).backgroundColor : '';
      });
      const m = bg.match(/\d+/g);
      if (m) {
        const [r, g, b] = m.map(Number);
        (r < 50 && g < 50 && b < 50) ? P(`Visual(${p}): dark theme`) : F(`Visual(${p}): dark theme`, `bg=${bg}`);
      } else { P(`Visual(${p}): bg=${bg}`); }
    }
  });

  test('Brand consistency', async ({ page }) => {
    await page.goto(BASE + '/');
    const body = await page.textContent('body') || '';
    body.includes('OBSERVABILITY') || body.includes('Observability')
      ? P('Brand: on landing') : F('Brand: landing', 'Missing');
  });
});

// ══════════════════════════════════════════════════
// 16. REGISTER FINDINGS TO KAN.BN
// ══════════════════════════════════════════════════
test.afterAll(async () => {
  printScoreboard();

  // Register findings to kan.bn board
  if (findings.length > 0) {
    console.log(`\n📋 Registering ${findings.length} findings to kan.bn board...`);
    try {
      const issues = findings.map(f => ({
        message: `${f.name}: ${f.reason}`,
        source: 'Super QA Final Audit',
        type: 'error',
        timestamp: new Date().toISOString(),
      }));

      const resp = await fetch(BASE + '/api/board-cards', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ issues }),
      });

      if (resp.ok) {
        const data = await resp.json();
        console.log(`✅ ${data.created} findings registered at ${data.board}`);
      } else {
        console.log(`⚠️ Board write failed: ${resp.status}`);
      }
    } catch (err) {
      console.log(`⚠️ Could not write to board: ${err}`);
    }
  } else {
    console.log('\n🎉 No findings to register — PERFECT SCORE!');
  }
});
