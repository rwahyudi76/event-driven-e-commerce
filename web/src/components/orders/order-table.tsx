"use client";

import { cn } from "@/lib/utils";
import { StatusBadge, StatusType } from "@/components/common/status-badge";
import Link from "next/link";

export interface OrderRow {
  id: string;
  status: StatusType;
  payment: StatusType;
  sagaHealth: StatusType[];
  timestamp: string;
  customer: string;
  amount: string;
}

interface OrderTableProps {
  orders: OrderRow[];
  className?: string;
}

export function OrderTable({ orders, className }: OrderTableProps) {
  return (
    <div
      data-testid="order-table"
      className={cn("bg-surface-container-low rounded-lg overflow-hidden", className)}
    >
      <div className="overflow-x-auto">
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-surface-container-high">
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Order ID
              </th>
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Status
              </th>
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Payment
              </th>
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Saga Health
              </th>
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Amount
              </th>
              <th className="text-left px-4 py-3 text-[10px] font-medium tracking-wider uppercase text-on-surface-variant">
                Timestamp
              </th>
            </tr>
          </thead>
          <tbody>
            {orders.map((order) => (
              <tr
                key={order.id}
                className="border-b border-surface-container-high/50 hover:bg-surface-container transition-colors"
              >
                <td className="px-4 py-3">
                  <Link
                    href={`/orders/${order.id}`}
                    data-testid={`order-link-${order.id}`}
                    className="font-mono text-primary hover:underline"
                  >
                    {order.id}
                  </Link>
                </td>
                <td className="px-4 py-3">
                  <StatusBadge status={order.status} />
                </td>
                <td className="px-4 py-3">
                  <StatusBadge status={order.payment} />
                </td>
                <td className="px-4 py-3">
                  <div className="flex gap-0.5">
                    {order.sagaHealth.map((s, i) => {
                      const colorMap: Record<string, string> = {
                        completed: "bg-secondary",
                        success: "bg-secondary",
                        healthy: "bg-secondary",
                        failed: "bg-error",
                        error: "bg-error",
                        processing: "bg-primary-container",
                        pending: "bg-outline",
                        warning: "bg-tertiary",
                        degraded: "bg-tertiary",
                        info: "bg-primary-container",
                      };
                      return (
                        <span
                          key={i}
                          className={cn(
                            "w-2 h-2 rounded-sm",
                            colorMap[s] || "bg-outline"
                          )}
                        />
                      );
                    })}
                  </div>
                </td>
                <td className="px-4 py-3 font-mono text-on-surface">
                  {order.amount}
                </td>
                <td className="px-4 py-3 font-mono text-on-surface-variant">
                  {order.timestamp}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
