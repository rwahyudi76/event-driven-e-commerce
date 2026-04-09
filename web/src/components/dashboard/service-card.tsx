"use client";

import { cn } from "@/lib/utils";
import { StatusBadge, StatusType } from "@/components/common/status-badge";

interface ServiceCardProps {
  name: string;
  status: StatusType;
  responseTime: string;
  errorRate: string;
  requestVolume: number[];
  className?: string;
}

export function ServiceCard({
  name,
  status,
  responseTime,
  errorRate,
  requestVolume,
  className,
}: ServiceCardProps) {
  const maxVol = Math.max(...requestVolume, 1);
  return (
    <div
      data-testid={`service-card-${name.toLowerCase().replace(/\s+/g, "-")}`}
      className={cn(
        "bg-surface-container-low p-4 rounded-lg flex flex-col gap-3",
        className
      )}
    >
      <div className="flex items-center justify-between">
        <span className="text-sm font-medium text-on-surface">{name}</span>
        <StatusBadge status={status} />
      </div>
      <div className="grid grid-cols-2 gap-3 text-xs">
        <div>
          <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
            Response Time
          </span>
          <span className="font-mono text-on-surface">{responseTime}</span>
        </div>
        <div>
          <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
            Error Rate
          </span>
          <span className="font-mono text-on-surface">{errorRate}</span>
        </div>
      </div>
      <div className="flex items-end gap-0.5 h-8">
        {requestVolume.map((vol, i) => (
          <div
            key={i}
            className="flex-1 rounded-sm bg-primary/30"
            style={{ height: `${(vol / maxVol) * 100}%`, minHeight: 2 }}
          />
        ))}
      </div>
      <span className="text-[10px] text-on-surface-variant">
        Request volume (last 12h)
      </span>
    </div>
  );
}
