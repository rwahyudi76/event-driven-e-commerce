"use client";

import { useState } from "react";
import { OrderTable, OrderRow } from "@/components/orders/order-table";
import { StatusType } from "@/components/common/status-badge";
import { Download, Search, ChevronDown, AlertTriangle } from "lucide-react";
import {
  ResponsiveContainer,
  BarChart,
  Bar,
  XAxis,
  YAxis,
  Tooltip,
} from "recharts";

const mockOrders: OrderRow[] = [
  {
    id: "ORD-7729-XC",
    status: "failed",
    payment: "failed",
    sagaHealth: ["completed", "completed", "failed", "error"],
    timestamp: "2026-03-29 14:32:08",
    customer: "usr_29401",
    amount: "$284.50",
  },
  {
    id: "ORD-7730-AL",
    status: "completed",
    payment: "completed",
    sagaHealth: ["completed", "completed", "completed", "completed"],
    timestamp: "2026-03-29 14:31:55",
    customer: "usr_18203",
    amount: "$142.00",
  },
  {
    id: "ORD-7731-BN",
    status: "processing",
    payment: "processing",
    sagaHealth: ["completed", "completed", "processing", "pending"],
    timestamp: "2026-03-29 14:31:42",
    customer: "usr_33102",
    amount: "$67.99",
  },
  {
    id: "ORD-7732-QM",
    status: "completed",
    payment: "completed",
    sagaHealth: ["completed", "completed", "completed", "completed"],
    timestamp: "2026-03-29 14:31:28",
    customer: "usr_44019",
    amount: "$521.75",
  },
  {
    id: "ORD-7733-DK",
    status: "pending",
    payment: "pending",
    sagaHealth: ["completed", "pending", "pending", "pending"],
    timestamp: "2026-03-29 14:31:15",
    customer: "usr_12908",
    amount: "$33.00",
  },
  {
    id: "ORD-7734-RC",
    status: "completed",
    payment: "completed",
    sagaHealth: ["completed", "completed", "completed", "completed"],
    timestamp: "2026-03-29 14:30:58",
    customer: "usr_55021",
    amount: "$189.25",
  },
  {
    id: "ORD-7735-FM",
    status: "failed",
    payment: "failed",
    sagaHealth: ["completed", "completed", "failed", "error"],
    timestamp: "2026-03-29 14:30:44",
    customer: "usr_67832",
    amount: "$412.00",
  },
  {
    id: "ORD-7736-PZ",
    status: "completed",
    payment: "completed",
    sagaHealth: ["completed", "completed", "completed", "completed"],
    timestamp: "2026-03-29 14:30:30",
    customer: "usr_29100",
    amount: "$78.50",
  },
  {
    id: "ORD-7737-TW",
    status: "processing",
    payment: "processing",
    sagaHealth: ["completed", "processing", "pending", "pending"],
    timestamp: "2026-03-29 14:30:18",
    customer: "usr_81204",
    amount: "$156.80",
  },
  {
    id: "ORD-7738-VX",
    status: "completed",
    payment: "completed",
    sagaHealth: ["completed", "completed", "completed", "completed"],
    timestamp: "2026-03-29 14:30:02",
    customer: "usr_43019",
    amount: "$92.40",
  },
];

const heatmapData = [
  { service: "User", p50: 32, p95: 68, p99: 120 },
  { service: "Order", p50: 65, p95: 142, p99: 280 },
  { service: "Product", p50: 28, p95: 55, p99: 95 },
  { service: "Payment", p50: 120, p95: 340, p99: 890 },
  { service: "Notification", p50: 15, p95: 42, p99: 78 },
  { service: "Inventory", p50: 45, p95: 98, p99: 185 },
];

const serviceOptions = ["All Services", "User Service", "Order Service", "Product Service", "Payment Service"];
const statusOptions: { label: string; value: string }[] = [
  { label: "All Statuses", value: "all" },
  { label: "Completed", value: "completed" },
  { label: "Failed", value: "failed" },
  { label: "Processing", value: "processing" },
  { label: "Pending", value: "pending" },
];

export default function OrdersPage() {
  const [searchQuery, setSearchQuery] = useState("");
  const [serviceFilter, setServiceFilter] = useState("All Services");
  const [statusFilter, setStatusFilter] = useState("all");

  const filteredOrders = mockOrders.filter((order) => {
    if (statusFilter !== "all" && order.status !== statusFilter) return false;
    if (searchQuery && !order.id.toLowerCase().includes(searchQuery.toLowerCase())) return false;
    return true;
  });

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-start justify-between">
        <div>
          <h1 className="text-lg font-semibold text-on-surface">
            System Order Registry
          </h1>
          <p className="text-xs text-on-surface-variant mt-0.5">
            Saga orchestration monitoring and transaction tracing
          </p>
        </div>
        <button
          data-testid="export-traces-btn"
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-surface-container-high text-on-surface hover:bg-surface-bright transition-colors"
        >
          <Download className="w-3.5 h-3.5" />
          Export Traces
        </button>
      </div>

      {/* Filters */}
      <div className="flex items-center gap-2">
        <div className="relative">
          <select
            data-testid="service-filter"
            value={serviceFilter}
            onChange={(e) => setServiceFilter(e.target.value)}
            className="appearance-none bg-surface-container-low text-on-surface text-xs px-3 py-1.5 pr-7 rounded-lg outline-none focus:ring-1 focus:ring-primary/30"
          >
            {serviceOptions.map((opt) => (
              <option key={opt} value={opt}>{opt}</option>
            ))}
          </select>
          <ChevronDown className="w-3 h-3 text-on-surface-variant absolute right-2 top-1/2 -translate-y-1/2 pointer-events-none" />
        </div>
        <div className="relative">
          <select
            data-testid="status-filter"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
            className="appearance-none bg-surface-container-low text-on-surface text-xs px-3 py-1.5 pr-7 rounded-lg outline-none focus:ring-1 focus:ring-primary/30"
          >
            {statusOptions.map((opt) => (
              <option key={opt.value} value={opt.value}>{opt.label}</option>
            ))}
          </select>
          <ChevronDown className="w-3 h-3 text-on-surface-variant absolute right-2 top-1/2 -translate-y-1/2 pointer-events-none" />
        </div>
        <div className="text-xs text-on-surface-variant bg-surface-container-low px-3 py-1.5 rounded-lg">
          Last 24 Hours
        </div>
        <div className="relative flex-1 max-w-xs ml-auto">
          <Search className="w-3.5 h-3.5 text-on-surface-variant absolute left-2.5 top-1/2 -translate-y-1/2" />
          <input
            data-testid="order-search"
            type="text"
            placeholder="Search order ID..."
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="w-full bg-surface-container-low text-on-surface text-xs px-3 py-1.5 pl-8 rounded-lg outline-none focus:ring-1 focus:ring-primary/30 placeholder:text-on-surface-variant/50"
          />
        </div>
      </div>

      {/* Order Table */}
      <OrderTable orders={filteredOrders} />

      {/* Bottom Section */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
        {/* Service Performance Heatmap */}
        <div className="lg:col-span-2 bg-surface-container-low rounded-lg p-4">
          <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
            Service Performance Heatmap (Latency ms)
          </h3>
          <div className="h-48">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={heatmapData} barCategoryGap="20%">
                <XAxis
                  dataKey="service"
                  tick={{ fill: "#c2c6d6", fontSize: 10 }}
                  axisLine={{ stroke: "#424754" }}
                  tickLine={false}
                />
                <YAxis
                  tick={{ fill: "#c2c6d6", fontSize: 10 }}
                  axisLine={{ stroke: "#424754" }}
                  tickLine={false}
                />
                <Tooltip
                  contentStyle={{
                    background: "#262a30",
                    border: "none",
                    borderRadius: "0.25rem",
                    fontSize: 11,
                    color: "#e0e2ea",
                  }}
                />
                <Bar dataKey="p50" fill="#4edea3" radius={[1, 1, 0, 0]} name="p50" />
                <Bar dataKey="p95" fill="#adc6ff" radius={[1, 1, 0, 0]} name="p95" />
                <Bar dataKey="p99" fill="#ffb3ad" radius={[1, 1, 0, 0]} name="p99" />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>

        {/* Anomaly Detection */}
        <div className="bg-error/5 rounded-lg p-4 border-l-2 border-error">
          <div className="flex items-center gap-2 mb-3">
            <AlertTriangle className="w-4 h-4 text-error" />
            <h3 className="text-xs font-medium uppercase tracking-wider text-error">
              Critical Warning
            </h3>
          </div>
          <div className="space-y-3 text-xs">
            <div>
              <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
                Anomaly Detected
              </span>
              <span className="text-on-surface">
                Payment Service latency spike: p99 at 890ms (threshold: 500ms)
              </span>
            </div>
            <div>
              <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
                Cluster Health
              </span>
              <span className="text-on-surface">
                3/4 services healthy. Payment service circuit breaker: HALF-OPEN
              </span>
            </div>
            <div>
              <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
                Impact
              </span>
              <span className="text-on-surface">
                2 failed sagas in last 15 minutes. Compensating transactions active.
              </span>
            </div>
            <div>
              <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
                Recommended Action
              </span>
              <span className="text-primary">
                Investigate Payment Service gateway connection pool
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
