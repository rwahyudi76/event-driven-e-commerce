"use client";

import { cn } from "@/lib/utils";

export type StatusType =
  | "healthy"
  | "degraded"
  | "failed"
  | "processing"
  | "completed"
  | "pending"
  | "warning"
  | "success"
  | "error"
  | "info";

const statusConfig: Record<
  StatusType,
  { label: string; bg: string; text: string; dot: string }
> = {
  healthy: {
    label: "HEALTHY",
    bg: "bg-secondary/10",
    text: "text-secondary",
    dot: "bg-secondary",
  },
  completed: {
    label: "COMPLETED",
    bg: "bg-secondary/10",
    text: "text-secondary",
    dot: "bg-secondary",
  },
  success: {
    label: "SUCCESS",
    bg: "bg-secondary/10",
    text: "text-secondary",
    dot: "bg-secondary",
  },
  degraded: {
    label: "DEGRADED",
    bg: "bg-tertiary/10",
    text: "text-tertiary",
    dot: "bg-tertiary",
  },
  warning: {
    label: "WARNING",
    bg: "bg-tertiary/10",
    text: "text-tertiary",
    dot: "bg-tertiary",
  },
  failed: {
    label: "FAILED",
    bg: "bg-error/10",
    text: "text-error",
    dot: "bg-error",
  },
  error: {
    label: "ERROR",
    bg: "bg-error/10",
    text: "text-error",
    dot: "bg-error",
  },
  processing: {
    label: "PROCESSING",
    bg: "bg-primary-container/10",
    text: "text-primary",
    dot: "bg-primary-container",
  },
  pending: {
    label: "PENDING",
    bg: "bg-outline/10",
    text: "text-on-surface-variant",
    dot: "bg-outline",
  },
  info: {
    label: "INFO",
    bg: "bg-primary-container/10",
    text: "text-primary",
    dot: "bg-primary-container",
  },
};

interface StatusBadgeProps {
  status: StatusType;
  label?: string;
  className?: string;
  showDot?: boolean;
}

export function StatusBadge({
  status,
  label,
  className,
  showDot = true,
}: StatusBadgeProps) {
  const config = statusConfig[status];
  return (
    <span
      data-testid={`status-badge-${status}`}
      className={cn(
        "inline-flex items-center gap-1.5 px-2 py-0.5 rounded text-[10px] font-medium tracking-wider uppercase",
        config.bg,
        config.text,
        className
      )}
    >
      {showDot && (
        <span
          className={cn("w-1.5 h-1.5 rounded-full", config.dot)}
          style={{
            boxShadow: `0 0 6px currentColor`,
          }}
        />
      )}
      {label || config.label}
    </span>
  );
}
