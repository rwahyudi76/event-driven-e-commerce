"use client";

import { usePathname } from "next/navigation";
import { useAuthStore } from "@/stores/auth";
import { Bell, LayoutGrid, LogOut } from "lucide-react";

export function Header() {
  const pathname = usePathname();
  const logout = useAuthStore((s) => s.logout);
  const user = useAuthStore((s) => s.user);

  const segments = pathname.split("/").filter(Boolean);
  const currentPage = segments[segments.length - 1] || "overview";

  return (
    <header
      data-testid="header"
      className="h-11 bg-surface-container-low flex items-center justify-between px-4"
    >
      {/* Breadcrumb */}
      <div className="flex items-center gap-1.5 text-xs">
        <span className="text-outline font-mono">engine</span>
        <span className="text-outline-variant">/</span>
        <span className="text-on-surface font-medium capitalize">
          {currentPage.replace(/-/g, " ")}
        </span>
      </div>

      {/* Actions */}
      <div className="flex items-center gap-1">
        <button
          data-testid="header-notifications"
          className="p-1.5 text-on-surface-variant hover:text-on-surface hover:bg-surface-container rounded transition-colors relative"
        >
          <Bell className="w-4 h-4" />
          <span className="absolute top-1 right-1 w-1.5 h-1.5 bg-secondary rounded-full" />
        </button>
        <button
          data-testid="header-grid"
          className="p-1.5 text-on-surface-variant hover:text-on-surface hover:bg-surface-container rounded transition-colors"
        >
          <LayoutGrid className="w-4 h-4" />
        </button>
        <div className="w-px h-5 bg-surface-container-high mx-1" />
        <button
          data-testid="header-user"
          onClick={logout}
          className="flex items-center gap-2 p-1.5 text-on-surface-variant hover:text-on-surface hover:bg-surface-container rounded transition-colors"
          title="Sign out"
        >
          <div className="w-5 h-5 rounded-full bg-primary-container flex items-center justify-center">
            <span className="text-[10px] font-bold text-on-primary-container">
              {user?.name?.charAt(0)?.toUpperCase() || "O"}
            </span>
          </div>
          <LogOut className="w-3.5 h-3.5" />
        </button>
      </div>
    </header>
  );
}
