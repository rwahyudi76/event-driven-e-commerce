/**
 * reqtrace — Client-side request tracing for React/Next.js.
 * Wraps fetch to measure per-request timing, detect N+1 patterns,
 * and log slow/duplicate API calls to the console during development.
 *
 * Usage:
 *   import { tracedFetch } from '@/lib/reqtrace';
 *   const res = await tracedFetch('/api/routes', { method: 'GET' });
 *
 * Remove by switching back to plain fetch. No server dependency.
 */

interface TraceEntry {
  url: string;
  method: string;
  durMs: number;
  status: number;
  timestamp: number;
}

const SLOW_THRESHOLD_MS = 1000;
const N1_THRESHOLD = 3;
const WINDOW_MS = 2000;

const recentCalls: TraceEntry[] = [];

function detectPatterns(entry: TraceEntry): void {
  // Clean old entries outside the window
  const cutoff = Date.now() - WINDOW_MS;
  while (recentCalls.length > 0 && recentCalls[0].timestamp < cutoff) {
    recentCalls.shift();
  }

  recentCalls.push(entry);

  // Slow request
  if (entry.durMs > SLOW_THRESHOLD_MS) {
    console.warn(
      `[reqtrace] Slow request: ${entry.method} ${entry.url} took ${entry.durMs}ms`
    );
  }

  // N+1 detection: same URL pattern called N+ times in window
  const pattern = entry.url.replace(/\/[0-9a-f-]{8,}/gi, '/:id');
  const count = recentCalls.filter(
    (c) => c.url.replace(/\/[0-9a-f-]{8,}/gi, '/:id') === pattern
  ).length;

  if (count >= N1_THRESHOLD) {
    console.warn(
      `[reqtrace] N+1 detected: ${pattern} called ${count}x in ${WINDOW_MS}ms window`
    );
  }

  // HTTP error
  if (entry.status >= 500) {
    console.error(
      `[reqtrace] Server error: ${entry.method} ${entry.url} returned ${entry.status}`
    );
  }
}

/**
 * Drop-in replacement for fetch that traces every call.
 * Only logs in development; in production it's a transparent passthrough.
 */
export async function tracedFetch(
  input: RequestInfo | URL,
  init?: RequestInit
): Promise<Response> {
  if (process.env.NODE_ENV === 'production') {
    return fetch(input, init);
  }

  const url = typeof input === 'string' ? input : input.toString();
  const method = init?.method?.toUpperCase() ?? 'GET';
  const start = performance.now();

  const res = await fetch(input, init);

  const durMs = Math.round(performance.now() - start);
  detectPatterns({ url, method, durMs, status: res.status, timestamp: Date.now() });

  return res;
}

export default tracedFetch;
