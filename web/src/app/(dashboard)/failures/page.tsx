"use client";

import { StatusBadge, StatusType } from "@/components/common/status-badge";

interface FailureEntry {
  id: string;
  service: string;
  errorType: string;
  count: number;
  lastOccurred: string;
  severity: StatusType;
  message: string;
}

interface CircuitBreaker {
  service: string;
  state: "CLOSED" | "OPEN" | "HALF_OPEN";
  failureRate: string;
  lastTripped: string;
  threshold: string;
}

const failures: FailureEntry[] = [
  {
    id: "f-001",
    service: "Payment Service",
    errorType: "ERR_GATEWAY_TIMEOUT",
    count: 47,
    lastOccurred: "2 min ago",
    severity: "error",
    message: "Stripe gateway connection timeout after 30s retry exhaustion",
  },
  {
    id: "f-002",
    service: "Inventory Service",
    errorType: "DB_LOCK_CONTENTION",
    count: 12,
    lastOccurred: "8 min ago",
    severity: "warning",
    message: "Row-level lock contention on stock_levels during high-concurrency reservations",
  },
  {
    id: "f-003",
    service: "Notification Service",
    errorType: "UNREACHABLE_PROVIDER_API",
    count: 8,
    lastOccurred: "15 min ago",
    severity: "warning",
    message: "SendGrid API connection refused — email delivery queued for retry",
  },
  {
    id: "f-004",
    service: "Order Service",
    errorType: "VALIDATION_FAILED",
    count: 5,
    lastOccurred: "22 min ago",
    severity: "warning",
    message: "Missing required field 'shipping_address' in order payload schema",
  },
  {
    id: "f-005",
    service: "Fraud Detection",
    errorType: "ML_MODEL_TIMEOUT",
    count: 3,
    lastOccurred: "45 min ago",
    severity: "warning",
    message: "Risk scoring model inference exceeded 5s SLA — fallback to rules engine",
  },
  {
    id: "f-006",
    service: "User Service",
    errorType: "AUTH_TOKEN_EXPIRED",
    count: 2,
    lastOccurred: "1 hr ago",
    severity: "info",
    message: "JWT refresh token expired — user session terminated gracefully",
  },
  {
    id: "f-007",
    service: "GraphQL Gateway",
    errorType: "RATE_LIMIT_EXCEEDED",
    count: 1,
    lastOccurred: "2 hr ago",
    severity: "info",
    message: "Client exceeded 1000 req/min rate limit — 429 returned",
  },
];

const circuitBreakers: CircuitBreaker[] = [
  { service: "User Service", state: "CLOSED", failureRate: "0.01%", lastTripped: "3 days ago", threshold: "5%" },
  { service: "Order Service", state: "CLOSED", failureRate: "0.02%", lastTripped: "2 days ago", threshold: "5%" },
  { service: "Product Service", state: "CLOSED", failureRate: "0.008%", lastTripped: "7 days ago", threshold: "5%" },
  { service: "Payment Service", state: "HALF_OPEN", failureRate: "4.2%", lastTripped: "2 min ago", threshold: "5%" },
  { service: "Notification Service", state: "CLOSED", failureRate: "0.03%", lastTripped: "1 day ago", threshold: "5%" },
  { service: "Inventory Service", state: "CLOSED", failureRate: "0.8%", lastTripped: "8 min ago", threshold: "5%" },
  { service: "Fraud Detection", state: "CLOSED", failureRate: "0.1%", lastTripped: "45 min ago", threshold: "5%" },
  { service: "Analytics Service", state: "CLOSED", failureRate: "0.005%", lastTripped: "14 days ago", threshold: "5%" },
];

const cbStateColors: Record<string, { bg: string; text: string }> = {
  CLOSED: { bg: "bg-secondary/10", text: "text-secondary" },
  OPEN: { bg: "bg-error/10", text: "text-error" },
  HALF_OPEN: { bg: "bg-tertiary/10", text: "text-tertiary" },
};

export default function FailuresPage() {
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-on-surface">Failure Log</h1>
        <p className="text-xs text-on-surface-variant mt-0.5">
          Recent failures, error aggregation, and circuit breaker status
        </p>
      </div>

      {/* Summary */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Total Failures (24h)</span>
          <div className="text-xl font-semibold text-error mt-1">78</div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Critical</span>
          <div className="text-xl font-semibold text-error mt-1">1</div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Open Circuits</span>
          <div className="text-xl font-semibold text-tertiary mt-1">1</div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">MTTR</span>
          <div className="text-xl font-semibold text-on-surface mt-1">4.2m</div>
        </div>
      </div>

      {/* Failure Table */}
      <div className="bg-surface-container-low rounded-lg overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-xs" data-testid="failure-table">
            <thead>
              <tr className="border-b border-surface-container-high">
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Service</th>
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Error Type</th>
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Count</th>
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Last Occurred</th>
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Severity</th>
                <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">Message</th>
              </tr>
            </thead>
            <tbody>
              {failures.map((f) => (
                <tr key={f.id} className="border-b border-surface-container-high/50 hover:bg-surface-container transition-colors">
                  <td className="px-4 py-3 text-on-surface">{f.service}</td>
                  <td className="px-4 py-3">
                    <span className="font-mono text-error text-[10px] px-1.5 py-0.5 rounded bg-error/10">
                      {f.errorType}
                    </span>
                  </td>
                  <td className="px-4 py-3 font-mono text-on-surface">{f.count}</td>
                  <td className="px-4 py-3 font-mono text-on-surface-variant">{f.lastOccurred}</td>
                  <td className="px-4 py-3">
                    <StatusBadge status={f.severity} />
                  </td>
                  <td className="px-4 py-3 text-on-surface-variant max-w-xs truncate">{f.message}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      {/* Circuit Breaker Status */}
      <div>
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-3">
          Circuit Breaker Status
        </h2>
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          {circuitBreakers.map((cb) => {
            const colors = cbStateColors[cb.state] || cbStateColors.CLOSED;
            return (
              <div
                key={cb.service}
                data-testid={`circuit-breaker-${cb.service.toLowerCase().replace(/\s+/g, "-")}`}
                className="bg-surface-container-low rounded-lg p-3"
              >
                <div className="flex items-center justify-between mb-2">
                  <span className="text-xs font-medium text-on-surface">{cb.service}</span>
                  <span className={`text-[10px] font-mono font-bold px-1.5 py-0.5 rounded ${colors.bg} ${colors.text}`}>
                    {cb.state.replace("_", "-")}
                  </span>
                </div>
                <div className="grid grid-cols-2 gap-2 text-[10px]">
                  <div>
                    <span className="text-on-surface-variant block">Failure Rate</span>
                    <span className="font-mono text-on-surface">{cb.failureRate}</span>
                  </div>
                  <div>
                    <span className="text-on-surface-variant block">Threshold</span>
                    <span className="font-mono text-on-surface">{cb.threshold}</span>
                  </div>
                  <div className="col-span-2">
                    <span className="text-on-surface-variant block">Last Tripped</span>
                    <span className="font-mono text-on-surface">{cb.lastTripped}</span>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
