"use client";

import { cn } from "@/lib/utils";
import toast from "react-hot-toast";

export interface DLQEntry {
  id: string;
  timestamp: string;
  origin: string;
  errorReason: string;
  errorCode: string;
  payload?: string;
}

interface DLQTableProps {
  entries: DLQEntry[];
  onRetry?: (id: string) => void;
  onSelect?: (entry: DLQEntry) => void;
  selectedId?: string;
  className?: string;
}

export function DLQTable({
  entries,
  onRetry,
  onSelect,
  selectedId,
  className,
}: DLQTableProps) {
  const handleRetry = (id: string) => {
    onRetry?.(id);
    toast.success(`Retry queued for ${id}`);
  };

  return (
    <div
      data-testid="dlq-table"
      className={cn("bg-surface-container-low rounded-lg overflow-hidden", className)}
    >
      <div className="px-4 py-3 border-b border-surface-container-high">
        <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant flex items-center gap-2">
          <span className="w-2 h-2 rounded-full bg-error" />
          Dead Letter Queue
        </h3>
      </div>
      <div className="overflow-x-auto">
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-surface-container-high">
              <th className="text-left px-4 py-2 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Timestamp
              </th>
              <th className="text-left px-4 py-2 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Origin
              </th>
              <th className="text-left px-4 py-2 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Error Reason
              </th>
              <th className="text-right px-4 py-2 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Actions
              </th>
            </tr>
          </thead>
          <tbody>
            {entries.map((entry) => (
              <tr
                key={entry.id}
                onClick={() => onSelect?.(entry)}
                className={cn(
                  "border-b border-surface-container-high/50 hover:bg-surface-container transition-colors cursor-pointer",
                  selectedId === entry.id && "bg-surface-container"
                )}
              >
                <td className="px-4 py-2 font-mono text-on-surface-variant whitespace-nowrap">
                  {entry.timestamp}
                </td>
                <td className="px-4 py-2">
                  <span className="font-mono text-primary">{entry.origin}</span>
                </td>
                <td className="px-4 py-2">
                  <span className="font-mono text-error text-[10px] px-1.5 py-0.5 rounded bg-error/10">
                    {entry.errorCode}
                  </span>
                  <span className="text-on-surface-variant ml-2">
                    {entry.errorReason}
                  </span>
                </td>
                <td className="px-4 py-2 text-right">
                  <button
                    data-testid={`dlq-retry-${entry.id}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      handleRetry(entry.id);
                    }}
                    className="text-[10px] font-medium tracking-wider uppercase px-2 py-1 rounded bg-primary-container/20 text-primary hover:bg-primary-container/30 transition-colors"
                  >
                    RETRY
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
