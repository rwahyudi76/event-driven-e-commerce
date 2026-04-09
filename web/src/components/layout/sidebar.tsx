"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/utils";
import {
  Activity,
  LayoutDashboard,
  ShoppingCart,
  Radio,
  Server,
  AlertTriangle,
  BarChart3,
  ScrollText,
  Settings,
  X,
} from "lucide-react";

const navItems = [
  { href: "/overview", label: "Overview", icon: LayoutDashboard },
  { href: "/services", label: "Services", icon: Server },
  { href: "/orders", label: "Orders", icon: ShoppingCart },
  { href: "/events", label: "Events", icon: Radio },
  { href: "/failures", label: "Failures", icon: AlertTriangle },
  { href: "/metrics", label: "Metrics", icon: BarChart3 },
  { href: "/logs", label: "Logs", icon: ScrollText },
  { href: "/settings", label: "Settings", icon: Settings },
];

interface SidebarProps {
  open: boolean;
  onClose: () => void;
}

export function Sidebar({ open, onClose }: SidebarProps) {
  const pathname = usePathname();
  return (
    <>
      {/* Mobile overlay */}
      {open && (
        <div
          className="fixed inset-0 bg-black/60 z-40 lg:hidden"
          onClick={onClose}
        />
      )}

      <aside
        data-testid="sidebar"
        className={cn(
          "fixed lg:static inset-y-0 left-0 z-50 w-56 bg-surface-container-low h-screen flex flex-col shrink-0 border-r border-surface-container-high/50 transition-transform duration-200",
          "lg:translate-x-0",
          open ? "translate-x-0" : "-translate-x-full"
        )}
      >
        <div className="px-4 py-5 flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <Activity className="w-5 h-5 text-primary" />
            <div>
              <div className="text-sm font-semibold text-on-surface tracking-tight">
                Observability
              </div>
              <div className="text-[10px] text-on-surface-variant tracking-wider uppercase">
                Engine v1.0
              </div>
            </div>
          </div>
          <button
            data-testid="sidebar-close"
            onClick={onClose}
            className="lg:hidden text-on-surface-variant hover:text-on-surface"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <nav className="flex-1 px-2 py-2 space-y-0.5 overflow-y-auto">
          {navItems.map((item) => {
            const active = pathname === item.href || pathname?.startsWith(item.href + "/");
            const Icon = item.icon;
            return (
              <Link
                key={item.href}
                href={item.href}
                data-testid={`nav-${item.label.toLowerCase()}`}
                onClick={onClose}
                className={cn(
                  "flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs font-medium transition-colors",
                  active
                    ? "bg-surface-container-high text-on-surface"
                    : "text-on-surface-variant hover:text-on-surface hover:bg-surface-container"
                )}
              >
                <Icon className="w-4 h-4 shrink-0" />
                {item.label}
              </Link>
            );
          })}
        </nav>
        <div className="px-4 py-4 border-t border-surface-container-high/50">
          <div className="flex items-center gap-2">
            <div className="w-7 h-7 rounded-lg bg-primary-container/20 flex items-center justify-center text-[10px] font-bold text-primary">
              SE
            </div>
            <div>
              <div className="text-xs font-medium text-on-surface">SRE Team</div>
              <div className="text-[10px] text-on-surface-variant">sre@acme.dev</div>
            </div>
          </div>
        </div>
      </aside>
    </>
  );
}
