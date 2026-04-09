"use client";

import { cn } from "@/lib/utils";
import { StatusType } from "@/components/common/status-badge";

export interface SagaStage {
  id: string;
  name: string;
  status: StatusType;
  timestamp: string;
  duration?: string;
}

interface SagaPipelineProps {
  stages: SagaStage[];
  className?: string;
}

const statusBorderColor: Record<string, string> = {
  completed: "border-secondary",
  success: "border-secondary",
  healthy: "border-secondary",
  failed: "border-error",
  error: "border-error",
  processing: "border-primary-container",
  pending: "border-outline",
  warning: "border-tertiary",
  degraded: "border-tertiary",
  info: "border-primary-container",
};

const statusBgColor: Record<string, string> = {
  completed: "bg-secondary/10",
  success: "bg-secondary/10",
  healthy: "bg-secondary/10",
  failed: "bg-error/10",
  error: "bg-error/10",
  processing: "bg-primary-container/10",
  pending: "bg-outline/10",
  warning: "bg-tertiary/10",
  degraded: "bg-tertiary/10",
  info: "bg-primary-container/10",
};

const statusTextColor: Record<string, string> = {
  completed: "text-secondary",
  success: "text-secondary",
  healthy: "text-secondary",
  failed: "text-error",
  error: "text-error",
  processing: "text-primary",
  pending: "text-on-surface-variant",
  warning: "text-tertiary",
  degraded: "text-tertiary",
  info: "text-primary",
};

const statusLineColor: Record<string, string> = {
  completed: "bg-secondary/50",
  success: "bg-secondary/50",
  healthy: "bg-secondary/50",
  failed: "bg-error/50",
  error: "bg-error/50",
  processing: "bg-primary-container/50",
  pending: "bg-outline/30",
  warning: "bg-tertiary/50",
  degraded: "bg-tertiary/50",
  info: "bg-primary-container/50",
};

export function SagaPipeline({ stages, className }: SagaPipelineProps) {
  return (
    <div
      data-testid="saga-pipeline"
      className={cn("flex items-start gap-0 overflow-x-auto py-4", className)}
    >
      {stages.map((stage, i) => (
        <div key={stage.id} className="flex items-center shrink-0">
          <div
            className={cn(
              "border-l-2 rounded-lg p-3 w-44",
              statusBorderColor[stage.status] || "border-outline",
              statusBgColor[stage.status] || "bg-outline/10"
            )}
          >
            <div
              className={cn(
                "text-[10px] font-medium uppercase tracking-wider mb-1",
                statusTextColor[stage.status] || "text-on-surface-variant"
              )}
            >
              {stage.status}
            </div>
            <div className="text-sm font-medium text-on-surface mb-2">
              {stage.name}
            </div>
            <div className="font-mono text-[10px] text-on-surface-variant">
              {stage.timestamp}
            </div>
            {stage.duration && (
              <div className="font-mono text-[10px] text-on-surface-variant mt-0.5">
                {stage.duration}
              </div>
            )}
          </div>
          {i < stages.length - 1 && (
            <div
              className={cn(
                "w-8 h-0.5 shrink-0",
                statusLineColor[stage.status] || "bg-outline/30"
              )}
            />
          )}
        </div>
      ))}
    </div>
  );
}
