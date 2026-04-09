"use client";

import { useParams } from "next/navigation";
import { SagaPipeline, SagaStage } from "@/components/orders/saga-pipeline";
import { StatusBadge, StatusType } from "@/components/common/status-badge";
import { RotateCcw, Download, Copy } from "lucide-react";
import toast from "react-hot-toast";

const tabs = ["DASHBOARD", "EXPLORER", "TRACING", "METRICS"] as const;

const sagaStages: SagaStage[] = [
  {
    id: "stage-1",
    name: "Order Created",
    status: "completed",
    timestamp: "14:31:42.102",
    duration: "12ms",
  },
  {
    id: "stage-2",
    name: "Stock Reserved",
    status: "completed",
    timestamp: "14:31:42.245",
    duration: "143ms",
  },
  {
    id: "stage-3",
    name: "Payment Processing",
    status: "failed",
    timestamp: "14:31:42.890",
    duration: "30,204ms",
  },
  {
    id: "stage-4",
    name: "Compensating",
    status: "error",
    timestamp: "14:32:13.094",
    duration: "in progress",
  },
];

interface TraceEvent {
  id: string;
  name: string;
  status: StatusType;
  timestamp: string;
  detail: string;
}

const traceEvents: TraceEvent[] = [
  {
    id: "te-1",
    name: "SagaStarted",
    status: "success",
    timestamp: "14:31:42.098",
    detail: "saga_id=saga-7729-xc pipeline=checkout-pipeline",
  },
  {
    id: "te-2",
    name: "ActivityTaskScheduled",
    status: "success",
    timestamp: "14:31:42.100",
    detail: "task=create_order queue=order-service",
  },
  {
    id: "te-3",
    name: "ActivityTaskCompleted",
    status: "success",
    timestamp: "14:31:42.112",
    detail: "task=create_order result=ORD-7729-XC duration=12ms",
  },
  {
    id: "te-4",
    name: "ActivityTaskScheduled",
    status: "success",
    timestamp: "14:31:42.115",
    detail: "task=reserve_stock queue=inventory-service",
  },
  {
    id: "te-5",
    name: "ActivityTaskCompleted",
    status: "success",
    timestamp: "14:31:42.245",
    detail: "task=reserve_stock sku=ELEC-4420 qty=2 duration=130ms",
  },
  {
    id: "te-6",
    name: "ActivityTaskScheduled",
    status: "processing",
    timestamp: "14:31:42.248",
    detail: "task=process_payment queue=payment-service",
  },
  {
    id: "te-7",
    name: "ActivityTaskStarted",
    status: "processing",
    timestamp: "14:31:42.890",
    detail: "task=process_payment worker=payment-worker-3",
  },
  {
    id: "te-8",
    name: "PaymentFailed",
    status: "error",
    timestamp: "14:32:13.094",
    detail: "error=ERR_GATEWAY_TIMEOUT gateway=stripe retry_count=3",
  },
  {
    id: "te-9",
    name: "CompensatingTransactionStarted",
    status: "error",
    timestamp: "14:32:13.098",
    detail: "compensating=release_stock,cancel_order saga_id=saga-7729-xc",
  },
];

export default function SagaTrackerPage() {
  const params = useParams();
  const orderId = params.orderId as string;

  const displayId = orderId || "ORD-7729-XC";

  const handleRerun = () => {
    toast.success("Saga re-run queued");
  };

  const handleSaveJson = () => {
    const data = {
      orderId: displayId,
      pipeline: "checkout-pipeline",
      stages: sagaStages,
      traceEvents,
    };
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `saga-${displayId}.json`;
    a.click();
    URL.revokeObjectURL(url);
    toast.success("Saga JSON saved");
  };

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col sm:flex-row items-start justify-between gap-3">
        <div className="flex items-center gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-3 mb-1">
              <h1 className="text-base sm:text-lg font-semibold text-on-surface font-mono">
                {displayId}
              </h1>
              <StatusBadge status="failed" label="SAGA_PARTIALLY_FAILED" />
            </div>
            <p className="text-xs text-on-surface-variant">
              Pipeline:{" "}
              <span className="font-mono text-primary">checkout-pipeline</span>
            </p>
          </div>
        </div>
        <div className="flex gap-2">
          <button
            data-testid="rerun-saga-btn"
            onClick={handleRerun}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-primary-container/20 text-primary hover:bg-primary-container/30 transition-colors"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            Re-run Saga
          </button>
          <button
            data-testid="save-json-btn"
            onClick={handleSaveJson}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-surface-container-high text-on-surface hover:bg-surface-bright transition-colors"
          >
            <Download className="w-3.5 h-3.5" />
            Save JSON
          </button>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex gap-0 border-b border-surface-container-high">
        {tabs.map((tab, i) => (
          <button
            key={tab}
            data-testid={`tab-${tab.toLowerCase()}`}
            className={`px-4 py-2 text-[10px] font-medium tracking-wider uppercase transition-colors ${
              i === 0
                ? "text-primary border-b-2 border-primary"
                : "text-on-surface-variant hover:text-on-surface"
            }`}
          >
            {tab}
          </button>
        ))}
      </div>

      {/* Visual Saga Pipeline */}
      <div className="bg-surface-container-low rounded-lg p-4">
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-2">
          Saga Pipeline
        </h2>
        <div className="overflow-x-auto">
          <SagaPipeline stages={sagaStages} />
        </div>
      </div>

      {/* Main Content: Timeline */}
      <div className="grid grid-cols-1 lg:grid-cols-5 gap-3">
        {/* Saga Details */}
        <div className="lg:col-span-2 bg-surface-container-low rounded-lg p-4">
          <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-3">
            Saga Details
          </h3>
          <div className="space-y-3 text-xs">
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Saga ID</span>
              <span className="font-mono text-primary">saga-7729-xc</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Pipeline</span>
              <span className="font-mono text-on-surface">checkout-pipeline</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Started</span>
              <span className="font-mono text-on-surface">14:31:42.098</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Duration</span>
              <span className="font-mono text-error">31,000ms</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Steps</span>
              <span className="font-mono text-on-surface">2/4 completed</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Failure Point</span>
              <span className="font-mono text-error">payment.process</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Error Code</span>
              <span className="font-mono text-error">ERR_GATEWAY_TIMEOUT</span>
            </div>
            <div className="flex justify-between">
              <span className="text-on-surface-variant">Retries</span>
              <span className="font-mono text-on-surface">3/3 exhausted</span>
            </div>
            <div className="flex justify-between items-center">
              <span className="text-on-surface-variant">Correlation ID</span>
              <div className="flex items-center gap-1">
                <span className="font-mono text-primary text-[10px]">corr-8842-xk</span>
                <button
                  data-testid="copy-correlation-id"
                  onClick={() => {
                    navigator.clipboard.writeText("corr-8842-xk");
                    toast.success("Copied");
                  }}
                  className="p-0.5 rounded hover:bg-surface-container-high"
                >
                  <Copy className="w-3 h-3 text-on-surface-variant" />
                </button>
              </div>
            </div>
          </div>
        </div>

        {/* Trace Events Timeline */}
        <div className="lg:col-span-3 bg-surface-container-low rounded-lg p-4">
          <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-3">
            Trace Events
          </h3>
          <div className="space-y-0 relative">
            <div className="absolute left-[7px] top-2 bottom-2 w-px bg-surface-container-high" />
            {traceEvents.map((event) => {
              const dotColor: Record<string, string> = {
                success: "bg-secondary",
                completed: "bg-secondary",
                healthy: "bg-secondary",
                processing: "bg-primary-container",
                error: "bg-error",
                failed: "bg-error",
                warning: "bg-tertiary",
                pending: "bg-outline",
                info: "bg-primary-container",
                degraded: "bg-tertiary",
              };
              return (
                <div
                  key={event.id}
                  className="flex gap-3 py-2 relative"
                >
                  <div className="relative z-10 mt-1">
                    <span
                      className={`w-[14px] h-[14px] rounded-full flex items-center justify-center ${
                        dotColor[event.status] || "bg-outline"
                      }`}
                      style={{ boxShadow: "0 0 6px currentColor" }}
                    >
                      <span className="w-1.5 h-1.5 rounded-full bg-surface" />
                    </span>
                  </div>
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2 mb-0.5">
                      <span className="text-xs font-medium text-on-surface">
                        {event.name}
                      </span>
                      <span className="font-mono text-[10px] text-on-surface-variant">
                        {event.timestamp}
                      </span>
                    </div>
                    <div className="font-mono text-[10px] text-on-surface-variant truncate">
                      {event.detail}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
