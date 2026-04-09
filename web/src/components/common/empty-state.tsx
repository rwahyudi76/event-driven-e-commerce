"use client";

import { cn } from "@/lib/utils";
import { Inbox, type LucideIcon } from "lucide-react";

interface EmptyStateProps {
  icon?: LucideIcon;
  title?: string;
  description?: string;
  action?: {
    label: string;
    onClick: () => void;
  };
  className?: string;
}

export function EmptyState({
  icon: Icon = Inbox,
  title = "No data",
  description = "Nothing to display yet.",
  action,
  className,
}: EmptyStateProps) {
  return (
    <div
      data-testid="empty-state"
      className={cn(
        "flex flex-col items-center justify-center gap-3 py-16 text-center",
        className
      )}
    >
      <Icon className="w-8 h-8 text-outline" />
      <div>
        <p className="text-sm font-medium text-on-surface mb-0.5">{title}</p>
        <p className="text-xs text-on-surface-variant">{description}</p>
      </div>
      {action && (
        <button
          data-testid="empty-state-action"
          onClick={action.onClick}
          className="px-3 py-1.5 bg-primary-container text-on-primary-container text-xs font-medium rounded hover:brightness-110 transition-all"
        >
          {action.label}
        </button>
      )}
    </div>
  );
}
