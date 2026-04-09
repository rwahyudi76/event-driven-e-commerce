"use client";

import { cn } from "@/lib/utils";
import { StatusType } from "@/components/common/status-badge";

export interface TraceNode {
  id: string;
  label: string;
  type: "exchange" | "queue" | "consumer" | "dlq";
  status: StatusType;
}

interface TraceTimelineProps {
  nodes: TraceNode[];
  className?: string;
}

const nodeColors: Record<string, { bg: string; border: string; text: string }> = {
  completed: { bg: "bg-secondary/10", border: "border-secondary", text: "text-secondary" },
  success: { bg: "bg-secondary/10", border: "border-secondary", text: "text-secondary" },
  healthy: { bg: "bg-secondary/10", border: "border-secondary", text: "text-secondary" },
  failed: { bg: "bg-error/10", border: "border-error", text: "text-error" },
  error: { bg: "bg-error/10", border: "border-error", text: "text-error" },
  processing: { bg: "bg-primary-container/10", border: "border-primary-container", text: "text-primary" },
  pending: { bg: "bg-outline/10", border: "border-outline", text: "text-on-surface-variant" },
  warning: { bg: "bg-tertiary/10", border: "border-tertiary", text: "text-tertiary" },
  degraded: { bg: "bg-tertiary/10", border: "border-tertiary", text: "text-tertiary" },
  info: { bg: "bg-primary-container/10", border: "border-primary-container", text: "text-primary" },
};

const typeIcons: Record<string, string> = {
  exchange: "EX",
  queue: "Q",
  consumer: "C",
  dlq: "DLQ",
};

export function TraceTimeline({ nodes, className }: TraceTimelineProps) {
  return (
    <div
      data-testid="trace-timeline"
      className={cn(
        "bg-surface-container-low rounded-lg p-4",
        className
      )}
    >
      <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
        Message Flow
      </h3>
      <div className="flex items-center gap-0 overflow-x-auto pb-2">
        {nodes.map((node, i) => {
          const colors = nodeColors[node.status] || nodeColors.pending;
          return (
            <div key={node.id} className="flex items-center shrink-0">
              <div
                className={cn(
                  "flex flex-col items-center gap-1.5 px-3 py-2 rounded-lg border",
                  colors.bg,
                  colors.border
                )}
              >
                <span
                  className={cn(
                    "text-[10px] font-mono font-bold",
                    colors.text
                  )}
                >
                  {typeIcons[node.type] || node.type}
                </span>
                <span className="text-[10px] text-on-surface font-medium whitespace-nowrap">
                  {node.label}
                </span>
              </div>
              {i < nodes.length - 1 && (
                <div className="flex items-center shrink-0">
                  <div className="w-6 h-px bg-outline/30" />
                  <div className="w-0 h-0 border-t-[3px] border-t-transparent border-b-[3px] border-b-transparent border-l-[5px] border-l-outline/30" />
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
