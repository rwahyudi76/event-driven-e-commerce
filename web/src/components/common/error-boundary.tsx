"use client";

import { Component, type ErrorInfo, type ReactNode } from "react";
import { AlertTriangle, RefreshCw } from "lucide-react";

interface ErrorBoundaryProps {
  children: ReactNode;
  fallback?: ReactNode;
}

interface ErrorBoundaryState {
  hasError: boolean;
  error: Error | null;
}

export class ErrorBoundary extends Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false, error: null };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { hasError: true, error };
  }

  componentDidCatch(error: Error, errorInfo: ErrorInfo) {
    console.error("[ErrorBoundary]", error, errorInfo);
  }

  render() {
    if (this.state.hasError) {
      if (this.props.fallback) return this.props.fallback;

      return (
        <div
          data-testid="error-boundary"
          className="flex flex-col items-center justify-center gap-3 py-16 text-center"
        >
          <AlertTriangle className="w-8 h-8 text-error" />
          <div>
            <p className="text-sm font-medium text-on-surface mb-1">
              Something went wrong
            </p>
            <p className="text-xs text-on-surface-variant font-mono max-w-sm">
              {this.state.error?.message || "Unknown error"}
            </p>
          </div>
          <button
            data-testid="error-boundary-retry"
            onClick={() => this.setState({ hasError: false, error: null })}
            className="flex items-center gap-1.5 px-3 py-1.5 bg-surface-container-high text-on-surface text-xs font-medium rounded hover:bg-surface-bright transition-colors"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            Retry
          </button>
        </div>
      );
    }

    return this.props.children;
  }
}
