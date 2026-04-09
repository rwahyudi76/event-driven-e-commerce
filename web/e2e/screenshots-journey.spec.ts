import { test, Page } from '@playwright/test';
import path from 'path';

/**
 * ╔══════════════════════════════════════════════════════════════╗
 * ║  SCREENSHOT JOURNEY — Event-Driven E-Commerce               ║
 * ║  Captures all screens for User Manual                        ║
 * ║  Roles: Admin, Seller, Customer + DevOps Operator            ║
 * ╚══════════════════════════════════════════════════════════════╝
 */

const BASE = 'http://localhost:3006';
const SS = path.join(__dirname, 'screenshots');

async function shot(page: Page, name: string) {
  await page.waitForTimeout(600);
  await page.screenshot({ path: path.join(SS, `${name}.png`), fullPage: true });
  console.log(`  📸 ${name}.png`);
}

async function setAuth(page: Page, role: string = 'admin') {
  await page.evaluate((r) => {
    localStorage.setItem('ede_token', 'mock-jwt-for-screenshots');
    localStorage.setItem('ede_user', JSON.stringify({
      id: `user-${r}-001`,
      email: `${r}@ecommerce.dev`,
      name: r.charAt(0).toUpperCase() + r.slice(1) + ' User',
      role: r,
    }));
  }, role);
}

// ══════════════════════════════════════════════════
// JOURNEY 1: PUBLIC PAGES (All Users)
// ══════════════════════════════════════════════════
test.describe('Journey 1: Public Pages', () => {
  test('01 — Landing Page', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/');
    await shot(page, '01-landing-page');
  });

  test('02 — Login Page', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/login');
    await shot(page, '02-login-page');
  });

  test('03 — Login Form Filled', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/login');
    await page.waitForLoadState('networkidle');
    await page.locator('input[type="email"]').first().fill('admin@ecommerce.dev');
    await page.locator('input[type="password"]').first().fill('••••••••');
    await shot(page, '03-login-filled');
  });

  test('04 — Register Page', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/register');
    await shot(page, '04-register-page');
  });

  test('05 — Register Form Filled', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/register');
    await page.waitForLoadState('networkidle');
    const nameInput = page.locator('input[placeholder*="name" i], input[name="name"], input[type="text"]').first();
    if (await nameInput.count() > 0) await nameInput.fill('John Doe');
    await page.locator('input[type="email"]').first().fill('john@ecommerce.dev');
    await page.locator('input[type="password"]').first().fill('SecureP@ss123');
    await shot(page, '05-register-filled');
  });
});

// ══════════════════════════════════════════════════
// JOURNEY 2: ADMIN — System Overview & Monitoring
// ══════════════════════════════════════════════════
test.describe('Journey 2: Admin — System Monitoring', () => {
  test('06 — Dashboard Overview', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await shot(page, '06-admin-overview');
  });

  test('07 — Service Registry', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/services');
    await page.waitForLoadState('networkidle');
    await shot(page, '07-admin-services');
  });

  test('08 — Order Saga Monitor', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/orders');
    await page.waitForLoadState('networkidle');
    await shot(page, '08-admin-orders');
  });

  test('09 — Saga Transaction Detail', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/orders/ORD-7729-XC');
    await page.waitForLoadState('networkidle');
    await shot(page, '09-admin-saga-detail');
  });

  test('10 — Event Broker View', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/events');
    await page.waitForLoadState('networkidle');
    await shot(page, '10-admin-events');
  });

  test('11 — Failure Log', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/failures');
    await page.waitForLoadState('networkidle');
    await shot(page, '11-admin-failures');
  });

  test('12 — Metrics Dashboard', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/metrics');
    await page.waitForLoadState('networkidle');
    await shot(page, '12-admin-metrics');
  });

  test('13 — System Logs', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/logs');
    await page.waitForLoadState('networkidle');
    await shot(page, '13-admin-logs');
  });

  test('14 — Settings', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/settings');
    await page.waitForLoadState('networkidle');
    await shot(page, '14-admin-settings');
  });
});

// ══════════════════════════════════════════════════
// JOURNEY 3: SELLER — Order & Product Focus
// ══════════════════════════════════════════════════
test.describe('Journey 3: Seller — Order Monitoring', () => {
  test('15 — Seller Overview', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'seller');
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await shot(page, '15-seller-overview');
  });

  test('16 — Seller Orders', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'seller');
    await page.goto(BASE + '/orders');
    await page.waitForLoadState('networkidle');
    await shot(page, '16-seller-orders');
  });

  test('17 — Seller Saga Trace', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'seller');
    await page.goto(BASE + '/orders/ORD-7729-XC');
    await page.waitForLoadState('networkidle');
    await shot(page, '17-seller-saga-trace');
  });

  test('18 — Seller Events', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'seller');
    await page.goto(BASE + '/events');
    await page.waitForLoadState('networkidle');
    await shot(page, '18-seller-events');
  });
});

// ══════════════════════════════════════════════════
// JOURNEY 4: CUSTOMER — Order Tracking
// ══════════════════════════════════════════════════
test.describe('Journey 4: Customer — Order Tracking', () => {
  test('19 — Customer Overview', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'customer');
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await shot(page, '19-customer-overview');
  });

  test('20 — Customer Orders', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'customer');
    await page.goto(BASE + '/orders');
    await page.waitForLoadState('networkidle');
    await shot(page, '20-customer-orders');
  });

  test('21 — Customer Order Detail', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'customer');
    await page.goto(BASE + '/orders/ORD-7729-XC');
    await page.waitForLoadState('networkidle');
    await shot(page, '21-customer-order-detail');
  });
});

// ══════════════════════════════════════════════════
// JOURNEY 5: DEVOPS — Infrastructure Monitoring
// ══════════════════════════════════════════════════
test.describe('Journey 5: DevOps — Infrastructure', () => {
  test('22 — DevOps Services Health', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/services');
    await page.waitForLoadState('networkidle');
    await shot(page, '22-devops-services');
  });

  test('23 — DevOps Event Broker', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/events');
    await page.waitForLoadState('networkidle');
    await shot(page, '23-devops-event-broker');
  });

  test('24 — DevOps Failures & Circuit Breakers', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/failures');
    await page.waitForLoadState('networkidle');
    await shot(page, '24-devops-failures');
  });

  test('25 — DevOps Prometheus Metrics', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/metrics');
    await page.waitForLoadState('networkidle');
    await shot(page, '25-devops-metrics');
  });

  test('26 — DevOps Log Viewer', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/logs');
    await page.waitForLoadState('networkidle');
    await shot(page, '26-devops-logs');
  });

  test('27 — DevOps Settings', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/settings');
    await page.waitForLoadState('networkidle');
    await shot(page, '27-devops-settings');
  });
});

// ══════════════════════════════════════════════════
// JOURNEY 6: MOBILE RESPONSIVE
// ══════════════════════════════════════════════════
test.describe('Journey 6: Mobile Views', () => {
  test('28 — Mobile Landing', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(BASE + '/');
    await shot(page, '28-mobile-landing');
  });

  test('29 — Mobile Login', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(BASE + '/login');
    await shot(page, '29-mobile-login');
  });

  test('30 — Mobile Dashboard', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await shot(page, '30-mobile-dashboard');
  });

  test('31 — Mobile Orders', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/orders');
    await page.waitForLoadState('networkidle');
    await shot(page, '31-mobile-orders');
  });

  test('32 — Tablet Dashboard', async ({ page }) => {
    await page.setViewportSize({ width: 768, height: 1024 });
    await page.goto(BASE + '/'); await setAuth(page, 'admin');
    await page.goto(BASE + '/overview');
    await page.waitForLoadState('networkidle');
    await shot(page, '32-tablet-dashboard');
  });
});
