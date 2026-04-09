"use client";

import { StatusBadge, StatusType } from "@/components/common/status-badge";
import { Sparkline } from "@/components/common/sparkline";

interface ServiceInfo {
  name: string;
  status: StatusType;
  uptime: string;
  latency: string;
  errorRate: string;
  endpointCount: number;
  sparklineData: number[];
  version: string;
  instances: number;
}

const services: ServiceInfo[] = [
  {
    name: "User Service",
    status: "healthy",
    uptime: "99.99%",
    latency: "45ms",
    errorRate: "0.01%",
    endpointCount: 12,
    sparklineData: [40, 42, 38, 45, 43, 48, 46, 44, 47, 45, 43, 45],
    version: "v2.4.1",
    instances: 3,
  },
  {
    name: "Product Service",
    status: "healthy",
    uptime: "99.98%",
    latency: "62ms",
    errorRate: "0.008%",
    endpointCount: 18,
    sparklineData: [58, 60, 55, 65, 62, 68, 64, 60, 63, 62, 61, 62],
    version: "v3.1.0",
    instances: 4,
  },
  {
    name: "Order Service",
    status: "healthy",
    uptime: "99.97%",
    latency: "89ms",
    errorRate: "0.02%",
    endpointCount: 22,
    sparklineData: [82, 85, 78, 92, 88, 95, 90, 86, 91, 89, 87, 89],
    version: "v4.0.2",
    instances: 5,
  },
  {
    name: "Payment Service",
    status: "degraded",
    uptime: "99.82%",
    latency: "234ms",
    errorRate: "0.15%",
    endpointCount: 8,
    sparklineData: [120, 150, 180, 200, 280, 340, 290, 250, 220, 240, 234, 230],
    version: "v2.8.4",
    instances: 3,
  },
  {
    name: "Notification Service",
    status: "healthy",
    uptime: "99.95%",
    latency: "28ms",
    errorRate: "0.03%",
    endpointCount: 6,
    sparklineData: [24, 26, 22, 30, 28, 32, 29, 27, 28, 28, 27, 28],
    version: "v1.9.0",
    instances: 2,
  },
  {
    name: "Analytics Service",
    status: "healthy",
    uptime: "99.94%",
    latency: "156ms",
    errorRate: "0.005%",
    endpointCount: 14,
    sparklineData: [140, 145, 138, 160, 155, 168, 158, 150, 156, 155, 154, 156],
    version: "v1.3.2",
    instances: 2,
  },
  {
    name: "Fraud Detection",
    status: "healthy",
    uptime: "99.96%",
    latency: "312ms",
    errorRate: "0.001%",
    endpointCount: 4,
    sparklineData: [290, 300, 285, 320, 310, 330, 315, 305, 312, 310, 308, 312],
    version: "v1.1.0",
    instances: 2,
  },
  {
    name: "GraphQL Gateway",
    status: "healthy",
    uptime: "99.99%",
    latency: "52ms",
    errorRate: "0.01%",
    endpointCount: 1,
    sparklineData: [48, 50, 45, 55, 52, 58, 54, 51, 53, 52, 51, 52],
    version: "v2.0.1",
    instances: 4,
  },
  {
    name: "Recommendation Engine",
    status: "healthy",
    uptime: "99.91%",
    latency: "198ms",
    errorRate: "0.04%",
    endpointCount: 5,
    sparklineData: [180, 185, 175, 200, 195, 210, 200, 192, 198, 196, 194, 198],
    version: "v0.9.3",
    instances: 2,
  },
];

export default function ServicesPage() {
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-on-surface">Service Registry</h1>
        <p className="text-xs text-on-surface-variant mt-0.5">
          Microservice health, latency, and endpoint monitoring
        </p>
      </div>

      {/* Summary row */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Total Services</span>
          <div className="text-xl font-semibold text-on-surface mt-1">{services.length}</div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Healthy</span>
          <div className="text-xl font-semibold text-secondary mt-1">
            {services.filter((s) => s.status === "healthy").length}
          </div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Degraded</span>
          <div className="text-xl font-semibold text-tertiary mt-1">
            {services.filter((s) => s.status === "degraded").length}
          </div>
        </div>
        <div className="bg-surface-container-low p-3 rounded-lg">
          <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">Total Instances</span>
          <div className="text-xl font-semibold text-on-surface mt-1">
            {services.reduce((sum, s) => sum + s.instances, 0)}
          </div>
        </div>
      </div>

      {/* Service Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
        {services.map((svc) => (
          <div
            key={svc.name}
            data-testid={`service-registry-${svc.name.toLowerCase().replace(/\s+/g, "-")}`}
            className="bg-surface-container-low rounded-lg p-4 flex flex-col gap-3"
          >
            <div className="flex items-center justify-between">
              <span className="text-sm font-medium text-on-surface">{svc.name}</span>
              <StatusBadge status={svc.status} />
            </div>
            <div className="grid grid-cols-3 gap-2 text-xs">
              <div>
                <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">Uptime</span>
                <span className="font-mono text-on-surface">{svc.uptime}</span>
              </div>
              <div>
                <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">Latency</span>
                <span className="font-mono text-on-surface">{svc.latency}</span>
              </div>
              <div>
                <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">Error Rate</span>
                <span className="font-mono text-on-surface">{svc.errorRate}</span>
              </div>
            </div>
            <Sparkline
              data={svc.sparklineData}
              color={svc.status === "degraded" ? "#ffb3ad" : "#4edea3"}
              height={28}
            />
            <div className="flex items-center justify-between text-[10px] text-on-surface-variant">
              <span>{svc.endpointCount} endpoints</span>
              <span className="font-mono">{svc.version}</span>
              <span>{svc.instances} instances</span>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
