"use client";

import { cn } from "@/lib/utils";
import { StatusBadge, StatusType } from "@/components/common/status-badge";

export interface StreamEvent {
  id: string;
  timestamp: string;
  status: StatusType;
  name: string;
  detail: string;
}

interface EventStreamProps {
  events: StreamEvent[];
  className?: string;
}

export function EventStream({ events, className }: EventStreamProps) {
  return (
    <div
      data-testid="event-stream"
      className={cn(
        "bg-surface-container-low rounded-lg flex flex-col h-full",
        className
      )}
    >
      <div className="px-4 py-3 border-b border-surface-container-high">
        <div className="flex items-center gap-2">
          <span className="w-2 h-2 rounded-full bg-secondary animate-pulse" />
          <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant">
            Live Event Stream
          </h3>
        </div>
      </div>
      <div className="flex-1 overflow-y-auto p-2 space-y-1">
        {events.map((event) => (
          <div
            key={event.id}
            className="px-3 py-2 rounded bg-surface-container hover:bg-surface-container-high transition-colors"
          >
            <div className="flex items-center gap-2 mb-1">
              <span className="font-mono text-[10px] text-on-surface-variant shrink-0">
                {event.timestamp}
              </span>
              <StatusBadge status={event.status} />
            </div>
            <div className="font-mono text-xs text-on-surface">
              {event.name}
            </div>
            <div className="font-mono text-[10px] text-on-surface-variant mt-0.5 truncate">
              {event.detail}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
