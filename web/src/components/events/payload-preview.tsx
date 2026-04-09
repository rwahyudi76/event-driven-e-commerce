"use client";

import { cn } from "@/lib/utils";
import toast from "react-hot-toast";
import { Copy, Download } from "lucide-react";

interface PayloadPreviewProps {
  payload: string;
  traceId?: string;
  className?: string;
}

function syntaxHighlight(json: string): string {
  return json
    .replace(
      /("(\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?)/g,
      (match) => {
        if (match.endsWith(":")) {
          return `<span class="text-primary">${match}</span>`;
        }
        return `<span class="text-secondary">${match}</span>`;
      }
    )
    .replace(/\b(true|false)\b/g, '<span class="text-tertiary">$1</span>')
    .replace(/\b(null)\b/g, '<span class="text-on-surface-variant">$1</span>')
    .replace(/\b(\d+\.?\d*)\b/g, '<span class="text-tertiary">$1</span>');
}

export function PayloadPreview({
  payload,
  traceId,
  className,
}: PayloadPreviewProps) {
  let formatted: string;
  try {
    formatted = JSON.stringify(JSON.parse(payload), null, 2);
  } catch {
    formatted = payload;
  }

  const handleCopy = () => {
    navigator.clipboard.writeText(formatted);
    toast.success("JSON copied to clipboard");
  };

  const handleExport = () => {
    const blob = new Blob([formatted], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = traceId ? `trace-${traceId}.json` : "payload.json";
    a.click();
    URL.revokeObjectURL(url);
    toast.success("Trace exported");
  };

  return (
    <div
      data-testid="payload-preview"
      className={cn(
        "bg-surface-container-low rounded-lg flex flex-col h-full",
        className
      )}
    >
      <div className="px-4 py-3 border-b border-surface-container-high flex items-center justify-between">
        <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant">
          Payload Preview
        </h3>
        <div className="flex gap-1">
          <button
            data-testid="copy-json-btn"
            onClick={handleCopy}
            className="p-1.5 rounded hover:bg-surface-container-high transition-colors text-on-surface-variant hover:text-on-surface"
          >
            <Copy className="w-3.5 h-3.5" />
          </button>
          <button
            data-testid="export-trace-btn"
            onClick={handleExport}
            className="p-1.5 rounded hover:bg-surface-container-high transition-colors text-on-surface-variant hover:text-on-surface"
          >
            <Download className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
      <div className="flex-1 overflow-auto p-4">
        <pre
          className="font-mono text-[11px] leading-relaxed text-on-surface"
          dangerouslySetInnerHTML={{
            __html: syntaxHighlight(formatted),
          }}
        />
      </div>
      {traceId && (
        <div className="px-4 py-2 border-t border-surface-container-high">
          <span className="text-[10px] text-on-surface-variant">
            Trace:{" "}
            <span className="font-mono text-primary">{traceId}</span>
          </span>
        </div>
      )}
    </div>
  );
}
