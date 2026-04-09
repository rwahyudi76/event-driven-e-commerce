"use client";

import { cn } from "@/lib/utils";
import { Sparkline } from "@/components/common/sparkline";
import { ArrowUpRight, ArrowDownRight } from "lucide-react";

interface StatCardProps {
  label: string;
  value: string;
  trend?: { value: string; positive: boolean };
  sparklineData?: number[];
  sparklineColor?: string;
  className?: string;
}

export function StatCard({
  label,
  value,
  trend,
  sparklineData,
  sparklineColor = "#adc6ff",
  className,
}: StatCardProps) {
  return (
    <div
      data-testid="stat-card"
      className={cn(
        "bg-surface-container-low p-4 rounded-lg flex flex-col gap-2",
        className
      )}
    >
      <span className="text-[10px] font-medium tracking-widest uppercase text-on-surface-variant">
        {label}
      </span>
      <div className="flex items-end justify-between gap-3">
        <div className="flex flex-col gap-1">
          <span className="text-2xl font-semibold text-on-surface tabular-nums">
            {value}
          </span>
          {trend && (
            <span
              className={cn(
                "inline-flex items-center gap-0.5 text-xs font-medium",
                trend.positive ? "text-secondary" : "text-error"
              )}
            >
              {trend.positive ? (
                <ArrowUpRight className="w-3 h-3" />
              ) : (
                <ArrowDownRight className="w-3 h-3" />
              )}
              {trend.value}
            </span>
          )}
        </div>
        {sparklineData && (
          <Sparkline
            data={sparklineData}
            color={sparklineColor}
            height={36}
            className="w-24 shrink-0"
          />
        )}
      </div>
    </div>
  );
}
