"use client";

import { cn } from "@/lib/utils";
import { Sparkline } from "@/components/common/sparkline";

interface QueueCardProps {
  name: string;
  messageRate: string;
  queueDepth: number;
  activeConsumers: number;
  throughputData: number[];
  className?: string;
}

export function QueueCard({
  name,
  messageRate,
  queueDepth,
  activeConsumers,
  throughputData,
  className,
}: QueueCardProps) {
  return (
    <div
      data-testid={`queue-card-${name.toLowerCase().replace(/_/g, "-")}`}
      className={cn(
        "bg-surface-container-low p-4 rounded-lg flex flex-col gap-3",
        className
      )}
    >
      <div className="flex items-center justify-between">
        <span className="font-mono text-xs font-medium text-primary">
          {name}
        </span>
        <span className="w-2 h-2 rounded-full bg-secondary animate-pulse" />
      </div>
      <div className="grid grid-cols-3 gap-2 text-xs">
        <div>
          <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
            Rate
          </span>
          <span className="font-mono text-on-surface font-medium">{messageRate}</span>
        </div>
        <div>
          <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
            Depth
          </span>
          <span className="font-mono text-on-surface font-medium">
            {queueDepth.toLocaleString()}
          </span>
        </div>
        <div>
          <span className="text-on-surface-variant block text-[10px] uppercase tracking-wider mb-0.5">
            Consumers
          </span>
          <span className="font-mono text-on-surface font-medium">
            {activeConsumers}
          </span>
        </div>
      </div>
      <Sparkline data={throughputData} color="#4edea3" height={28} />
    </div>
  );
}
