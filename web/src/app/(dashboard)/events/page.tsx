"use client";

import { useState } from "react";
import { QueueCard } from "@/components/events/queue-card";
import { DLQTable, DLQEntry } from "@/components/events/dlq-table";
import { PayloadPreview } from "@/components/events/payload-preview";
import { TraceTimeline, TraceNode } from "@/components/events/trace-timeline";

const queues = [
  {
    name: "ORDER_EVENTS",
    messageRate: "842/min",
    queueDepth: 1204,
    activeConsumers: 8,
    throughputData: [720, 750, 800, 780, 820, 840, 810, 860, 830, 850, 842, 855],
  },
  {
    name: "PAYMENT_EVENTS",
    messageRate: "634/min",
    queueDepth: 328,
    activeConsumers: 6,
    throughputData: [580, 610, 590, 640, 620, 650, 630, 660, 640, 648, 634, 645],
  },
  {
    name: "NOTIFICATION_EVENTS",
    messageRate: "1,204/min",
    queueDepth: 89,
    activeConsumers: 12,
    throughputData: [1100, 1050, 1150, 1120, 1180, 1200, 1160, 1220, 1190, 1210, 1204, 1215],
  },
];

const dlqEntries: DLQEntry[] = [
  {
    id: "dlq-001",
    timestamp: "14:32:08.442",
    origin: "payment-service",
    errorReason: "Gateway connection timeout after 30s",
    errorCode: "ERR_GATEWAY_TIMEOUT",
    payload: JSON.stringify({
      event_type: "payment.process",
      order_id: "ORD-7729-XC",
      amount: 284.50,
      currency: "USD",
      gateway: "stripe",
      customer_id: "usr_29401",
      metadata: {
        retry_count: 3,
        last_attempt: "2026-03-29T14:32:05Z",
        correlation_id: "corr-8842-xk-payment",
      },
    }),
  },
  {
    id: "dlq-002",
    timestamp: "14:31:22.119",
    origin: "order-service",
    errorReason: "Schema validation failed: missing required field 'shipping_address'",
    errorCode: "VALIDATION_FAILED",
    payload: JSON.stringify({
      event_type: "order.validate",
      order_id: "ORD-7735-FM",
      items: [
        { sku: "ELEC-4420", qty: 1, price: 312.00 },
        { sku: "ACC-1102", qty: 2, price: 50.00 },
      ],
      customer_id: "usr_67832",
      metadata: {
        source: "web-checkout",
        session_id: "sess_88201",
      },
    }),
  },
  {
    id: "dlq-003",
    timestamp: "14:30:45.887",
    origin: "inventory-service",
    errorReason: "Database row lock contention on stock_levels table",
    errorCode: "DB_LOCK_CONTENTION",
    payload: JSON.stringify({
      event_type: "stock.reserve",
      order_id: "ORD-7737-TW",
      sku: "FURN-2201",
      warehouse: "US-EAST-1",
      requested_qty: 5,
      lock_wait_ms: 12400,
      metadata: {
        deadlock_count: 2,
        table: "stock_levels",
      },
    }),
  },
  {
    id: "dlq-004",
    timestamp: "14:29:33.204",
    origin: "notification-service",
    errorReason: "Email provider API unreachable: connection refused",
    errorCode: "UNREACHABLE_PROVIDER_API",
    payload: JSON.stringify({
      event_type: "notification.send",
      notification_type: "order_confirmation",
      recipient: "customer@example.com",
      channel: "email",
      provider: "sendgrid",
      order_id: "ORD-7734-RC",
      metadata: {
        retry_count: 5,
        first_attempt: "2026-03-29T14:25:01Z",
      },
    }),
  },
];

const traceNodes: TraceNode[] = [
  { id: "tn-1", label: "order.exchange", type: "exchange", status: "completed" },
  { id: "tn-2", label: "payment.queue", type: "queue", status: "completed" },
  { id: "tn-3", label: "payment-consumer", type: "consumer", status: "failed" },
  { id: "tn-4", label: "payment.dlq", type: "dlq", status: "error" },
];

export default function EventsPage() {
  const [selectedDLQ, setSelectedDLQ] = useState<DLQEntry | null>(dlqEntries[0]);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-on-surface">Event Broker</h1>
        <p className="text-xs text-on-surface-variant mt-0.5">
          Message queue monitoring, dead letter inspection, and trace visualization
        </p>
      </div>

      {/* Queue Stats */}
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        {queues.map((queue) => (
          <QueueCard key={queue.name} {...queue} />
        ))}
      </div>

      {/* DLQ + Payload Preview */}
      <div className="grid grid-cols-1 lg:grid-cols-5 gap-3">
        <div className="lg:col-span-3">
          <DLQTable
            entries={dlqEntries}
            onSelect={setSelectedDLQ}
            selectedId={selectedDLQ?.id}
          />
        </div>
        <div className="lg:col-span-2 h-80">
          <PayloadPreview
            payload={selectedDLQ?.payload || "{}"}
            traceId={selectedDLQ ? `trace-${selectedDLQ.id}` : undefined}
          />
        </div>
      </div>

      {/* Trace Timeline */}
      <TraceTimeline nodes={traceNodes} />
    </div>
  );
}
