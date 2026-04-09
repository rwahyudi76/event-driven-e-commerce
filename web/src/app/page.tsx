"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { useAuthStore } from "@/stores/auth";
import { Activity, ArrowRight, Shield, Zap } from "lucide-react";

export default function LandingPage() {
  const router = useRouter();
  const token = useAuthStore((s) => s.token);

  useEffect(() => {
    useAuthStore.getState().hydrate();
  }, []);

  useEffect(() => {
    if (token) {
      router.replace("/overview");
    }
  }, [token, router]);

  if (token) return null;

  return (
    <div className="min-h-screen bg-background technical-grid flex flex-col items-center justify-center px-4">
      <div className="max-w-lg w-full text-center space-y-8">
        <div className="space-y-3">
          <div className="flex items-center justify-center gap-2 mb-6">
            <Activity className="w-8 h-8 text-secondary" />
          </div>
          <h1 className="text-3xl font-semibold tracking-tight text-on-surface">
            <span className="text-gradient-brand">OBSERVABILITY ENGINE</span>
          </h1>
          <p className="text-sm text-on-surface-variant font-mono tracking-wide uppercase">
            Saga Sentinel / v1.4.8
          </p>
        </div>

        <p className="text-on-surface-variant text-sm leading-relaxed max-w-sm mx-auto">
          Real-time monitoring for event-driven e-commerce infrastructure.
          Trace sagas, inspect failures, analyze metrics.
        </p>

        <div className="grid grid-cols-3 gap-3 text-center">
          <div className="bg-surface-container-low p-3 rounded">
            <Zap className="w-4 h-4 text-primary mx-auto mb-1.5" />
            <span className="text-xs text-on-surface-variant">
              Event Tracing
            </span>
          </div>
          <div className="bg-surface-container-low p-3 rounded">
            <Shield className="w-4 h-4 text-secondary mx-auto mb-1.5" />
            <span className="text-xs text-on-surface-variant">
              Saga Monitor
            </span>
          </div>
          <div className="bg-surface-container-low p-3 rounded">
            <Activity className="w-4 h-4 text-tertiary mx-auto mb-1.5" />
            <span className="text-xs text-on-surface-variant">
              Live Metrics
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-2.5">
          <Link
            href="/login"
            data-testid="landing-login-link"
            className="flex items-center justify-center gap-2 w-full py-2.5 bg-primary-container text-on-primary-container text-sm font-medium rounded hover:brightness-110 transition-all"
          >
            Sign In
            <ArrowRight className="w-4 h-4" />
          </Link>
          <Link
            href="/register"
            data-testid="landing-register-link"
            className="flex items-center justify-center gap-2 w-full py-2.5 bg-surface-container-high text-on-surface text-sm font-medium rounded hover:bg-surface-bright transition-all"
          >
            Create Account
          </Link>
        </div>

        <p className="text-xs text-outline font-mono">
          NODE_CLUSTER_01 / OPERATIONAL
        </p>
      </div>
    </div>
  );
}
