"use client";

import { cn } from "@/lib/utils";

interface LoadingProps {
  message?: string;
  className?: string;
  size?: "sm" | "md" | "lg";
}

export function Loading({
  message = "Loading...",
  className,
  size = "md",
}: LoadingProps) {
  const sizeClasses = {
    sm: "w-3 h-3 border",
    md: "w-5 h-5 border-2",
    lg: "w-8 h-8 border-2",
  };

  return (
    <div
      data-testid="loading"
      className={cn(
        "flex flex-col items-center justify-center gap-2 py-12",
        className
      )}
    >
      <div
        className={cn(
          "border-primary border-t-transparent rounded-full animate-spin",
          sizeClasses[size]
        )}
      />
      {message && (
        <span className="text-xs text-on-surface-variant font-mono">
          {message}
        </span>
      )}
    </div>
  );
}
