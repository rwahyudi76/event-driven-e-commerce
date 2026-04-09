"use client";

import { StatCard } from "@/components/dashboard/stat-card";
import { ServiceCard } from "@/components/dashboard/service-card";
import { EventStream, StreamEvent } from "@/components/dashboard/event-stream";
import { Globe, Zap } from "lucide-react";

const topStats = [
  {
    label: "Total Requests/s",
    value: "12,842",
    trend: { value: "+4.2%", positive: true },
    sparklineData: [82, 90, 78, 95, 88, 105, 98, 112, 108, 120, 115, 128],
    sparklineColor: "#adc6ff",
  },
  {
    label: "Order Throughput",
    value: "842/min",
    trend: { value: "+2.8%", positive: true },
    sparklineData: [60, 65, 58, 72, 68, 80, 75, 84, 78, 82, 86, 84],
    sparklineColor: "#4edea3",
  },
  {
    label: "Error Rate",
    value: "0.024%",
    trend: { value: "-0.003%", positive: true },
    sparklineData: [5, 3, 4, 2, 6, 3, 2, 4, 3, 2, 3, 2],
    sparklineColor: "#ffb4ab",
  },
  {
    label: "Avg Latency",
    value: "142ms",
    trend: { value: "-8ms", positive: true },
    sparklineData: [160, 155, 148, 152, 145, 140, 138, 142, 136, 144, 140, 142],
    sparklineColor: "#ffb3ad",
  },
];

const services = [
  {
    name: "User Service",
    status: "healthy" as const,
    responseTime: "45ms",
    errorRate: "0.01%",
    requestVolume: [80, 85, 90, 78, 95, 88, 92, 86, 90, 88, 94, 91],
  },
  {
    name: "Order Service",
    status: "healthy" as const,
    responseTime: "89ms",
    errorRate: "0.02%",
    requestVolume: [120, 115, 130, 125, 140, 135, 128, 142, 138, 145, 150, 148],
  },
  {
    name: "Product Service",
    status: "healthy" as const,
    responseTime: "62ms",
    errorRate: "0.008%",
    requestVolume: [200, 210, 195, 220, 215, 230, 225, 240, 235, 245, 250, 248],
  },
  {
    name: "Payment Service",
    status: "degraded" as const,
    responseTime: "234ms",
    errorRate: "0.15%",
    requestVolume: [60, 58, 65, 62, 70, 55, 48, 52, 58, 45, 50, 55],
  },
];

const liveEvents: StreamEvent[] = [
  {
    id: "evt-001",
    timestamp: "14:32:08.442",
    status: "success",
    name: "payment_completed",
    detail: "order_id=ORD-8842-XK amount=$142.50 gateway=stripe",
  },
  {
    id: "evt-002",
    timestamp: "14:32:07.891",
    status: "success",
    name: "order_created",
    detail: "order_id=ORD-8843-AL customer=usr_29401 items=3",
  },
  {
    id: "evt-003",
    timestamp: "14:32:07.234",
    status: "error",
    name: "payment_failed",
    detail: "order_id=ORD-8839-QM reason=insufficient_funds gateway=stripe",
  },
  {
    id: "evt-004",
    timestamp: "14:32:06.102",
    status: "success",
    name: "stock_reserved",
    detail: "order_id=ORD-8841-BN sku=ELEC-4420 qty=2 warehouse=US-EAST",
  },
  {
    id: "evt-005",
    timestamp: "14:32:05.887",
    status: "warning",
    name: "inventory_low",
    detail: "sku=ELEC-7891 remaining=3 threshold=5 warehouse=EU-WEST",
  },
  {
    id: "evt-006",
    timestamp: "14:32:04.556",
    status: "success",
    name: "notification_sent",
    detail: "type=order_confirmation user=usr_28955 channel=email",
  },
  {
    id: "evt-007",
    timestamp: "14:32:03.221",
    status: "success",
    name: "order_shipped",
    detail: "order_id=ORD-8835-RC carrier=fedex tracking=FX9928301",
  },
  {
    id: "evt-008",
    timestamp: "14:32:02.109",
    status: "error",
    name: "fraud_check_timeout",
    detail: "order_id=ORD-8840-DK latency=5200ms threshold=3000ms",
  },
  {
    id: "evt-009",
    timestamp: "14:32:01.445",
    status: "success",
    name: "refund_processed",
    detail: "order_id=ORD-8801-FM amount=$89.99 reason=customer_request",
  },
  {
    id: "evt-010",
    timestamp: "14:32:00.882",
    status: "success",
    name: "cart_checkout",
    detail: "session=sess_44201 items=5 subtotal=$312.40",
  },
];

const regions = [
  { name: "US-EAST", requests: "5.2k req/s", latency: "45ms", load: 85 },
  { name: "EU-WEST", requests: "4.1k req/s", latency: "68ms", load: 72 },
  { name: "APAC", requests: "3.5k req/s", latency: "112ms", load: 61 },
];

export default function OverviewPage() {
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-on-surface">System Health Dashboard</h1>
        <p className="text-xs text-on-surface-variant mt-0.5">
          Real-time observability across all microservices
        </p>
      </div>

      {/* Top Stats Row */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        {topStats.map((stat) => (
          <StatCard key={stat.label} {...stat} />
        ))}
      </div>

      {/* Main Content: Services + Event Stream */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
        {/* Core Service Registry */}
        <div className="lg:col-span-2 space-y-3">
          <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant">
            Core Service Registry
          </h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            {services.map((service) => (
              <ServiceCard key={service.name} {...service} />
            ))}
          </div>

          {/* Global Traffic Distribution */}
          <div className="bg-surface-container-low rounded-lg p-4">
            <div className="flex items-center gap-2 mb-4">
              <Globe className="w-4 h-4 text-on-surface-variant" />
              <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant">
                Global Traffic Distribution
              </h2>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
              {regions.map((region) => (
                <div
                  key={region.name}
                  className="bg-surface-container rounded-lg p-3"
                >
                  <div className="flex items-center gap-2 mb-2">
                    <Zap className="w-3 h-3 text-primary" />
                    <span className="font-mono text-xs text-primary font-medium">
                      {region.name}
                    </span>
                  </div>
                  <div className="text-lg font-semibold text-on-surface mb-1">
                    {region.requests}
                  </div>
                  <div className="flex items-center justify-between text-[10px] text-on-surface-variant mb-2">
                    <span>Latency: {region.latency}</span>
                    <span>Load: {region.load}%</span>
                  </div>
                  <div className="h-1.5 bg-surface-container-high rounded-full overflow-hidden">
                    <div
                      className="h-full bg-primary/60 rounded-full"
                      style={{ width: `${region.load}%` }}
                    />
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>

        {/* Live Event Stream */}
        <div className="lg:col-span-1 h-80 lg:h-[calc(100vh-220px)]">
          <EventStream events={liveEvents} />
        </div>
      </div>
    </div>
  );
}
