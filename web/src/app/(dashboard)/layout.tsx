"use client";

import { useState } from "react";
import { Sidebar } from "@/components/layout/sidebar";
import { ToastProvider } from "@/components/common/toast";
import { Menu } from "lucide-react";

export default function DashboardLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const [sidebarOpen, setSidebarOpen] = useState(false);

  return (
    <div className="flex h-screen overflow-hidden bg-surface">
      <Sidebar open={sidebarOpen} onClose={() => setSidebarOpen(false)} />

      <div className="flex-1 flex flex-col min-w-0">
        {/* Mobile header with hamburger */}
        <div className="lg:hidden flex items-center gap-3 px-4 py-3 bg-surface-container-low border-b border-surface-container-high/50">
          <button
            data-testid="sidebar-toggle"
            onClick={() => setSidebarOpen(true)}
            className="text-on-surface-variant hover:text-on-surface"
          >
            <Menu className="w-5 h-5" />
          </button>
          <span className="text-sm font-semibold text-on-surface">Observability Engine</span>
        </div>

        <main className="flex-1 overflow-y-auto">
          <div className="p-4 sm:p-6">{children}</div>
        </main>
      </div>
      <ToastProvider />
    </div>
  );
}
