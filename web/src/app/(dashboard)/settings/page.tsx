"use client";

import { useState } from "react";
import { Save, RotateCcw } from "lucide-react";
import toast from "react-hot-toast";

interface ServiceEndpoint {
  name: string;
  url: string;
  healthCheck: string;
  timeout: number;
}

const defaultEndpoints: ServiceEndpoint[] = [
  { name: "User Service", url: "http://user-svc:3001", healthCheck: "/health", timeout: 5000 },
  { name: "Order Service", url: "http://order-svc:3002", healthCheck: "/health", timeout: 5000 },
  { name: "Product Service", url: "http://product-svc:3003", healthCheck: "/health", timeout: 5000 },
  { name: "Payment Service", url: "http://payment-svc:3004", healthCheck: "/health", timeout: 10000 },
  { name: "Notification Service", url: "http://notification-svc:3005", healthCheck: "/health", timeout: 5000 },
  { name: "Analytics Service", url: "http://analytics-svc:3006", healthCheck: "/health", timeout: 8000 },
];

export default function SettingsPage() {
  const [endpoints, setEndpoints] = useState(defaultEndpoints);
  const [gatewayConfig, setGatewayConfig] = useState({
    rateLimitPerMinute: 1000,
    circuitBreakerThreshold: 5,
    retryAttempts: 3,
    retryDelayMs: 1000,
    timeoutMs: 30000,
  });
  const [notifications, setNotifications] = useState({
    emailAlerts: true,
    slackIntegration: true,
    pagerDuty: false,
    alertThresholdError: 5,
    alertThresholdLatency: 500,
  });

  const handleSave = () => {
    toast.success("Settings saved successfully");
  };

  const handleReset = () => {
    setEndpoints(defaultEndpoints);
    toast.success("Settings reset to defaults");
  };

  return (
    <div className="space-y-6 max-w-4xl">
      <div className="flex items-start justify-between">
        <div>
          <h1 className="text-lg font-semibold text-on-surface">Settings</h1>
          <p className="text-xs text-on-surface-variant mt-0.5">
            Gateway configuration, service endpoints, and notification preferences
          </p>
        </div>
        <div className="flex gap-2">
          <button
            data-testid="reset-settings-btn"
            onClick={handleReset}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-surface-container-high text-on-surface hover:bg-surface-bright transition-colors"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            Reset
          </button>
          <button
            data-testid="save-settings-btn"
            onClick={handleSave}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-primary-container/20 text-primary hover:bg-primary-container/30 transition-colors"
          >
            <Save className="w-3.5 h-3.5" />
            Save
          </button>
        </div>
      </div>

      {/* Gateway Configuration */}
      <div className="bg-surface-container-low rounded-lg p-4">
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
          Gateway Configuration
        </h2>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          {Object.entries(gatewayConfig).map(([key, value]) => (
            <div key={key}>
              <label className="text-[10px] font-medium tracking-wider uppercase text-on-surface-variant block mb-1">
                {key.replace(/([A-Z])/g, " $1").trim()}
              </label>
              <input
                data-testid={`gateway-${key}`}
                type="number"
                value={value}
                onChange={(e) =>
                  setGatewayConfig((prev) => ({
                    ...prev,
                    [key]: parseInt(e.target.value) || 0,
                  }))
                }
                className="w-full bg-surface-container text-on-surface text-xs font-mono px-3 py-2 rounded-lg outline-none focus:ring-1 focus:ring-primary/30"
              />
            </div>
          ))}
        </div>
      </div>

      {/* Service Endpoints */}
      <div className="bg-surface-container-low rounded-lg p-4">
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
          Service Endpoints
        </h2>
        <div className="space-y-3">
          {endpoints.map((ep, index) => (
            <div
              key={ep.name}
              className="grid grid-cols-2 sm:grid-cols-4 gap-3 items-center bg-surface-container rounded-lg p-3"
            >
              <div>
                <span className="text-[10px] text-on-surface-variant block mb-0.5">Service</span>
                <span className="text-xs text-on-surface">{ep.name}</span>
              </div>
              <div>
                <span className="text-[10px] text-on-surface-variant block mb-0.5">URL</span>
                <input
                  data-testid={`endpoint-url-${index}`}
                  type="text"
                  value={ep.url}
                  onChange={(e) => {
                    const updated = [...endpoints];
                    updated[index] = { ...ep, url: e.target.value };
                    setEndpoints(updated);
                  }}
                  className="w-full bg-surface-container-low text-on-surface text-xs font-mono px-2 py-1 rounded outline-none focus:ring-1 focus:ring-primary/30"
                />
              </div>
              <div>
                <span className="text-[10px] text-on-surface-variant block mb-0.5">Health Check</span>
                <span className="font-mono text-xs text-primary">{ep.healthCheck}</span>
              </div>
              <div>
                <span className="text-[10px] text-on-surface-variant block mb-0.5">Timeout</span>
                <span className="font-mono text-xs text-on-surface">{ep.timeout}ms</span>
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Notification Preferences */}
      <div className="bg-surface-container-low rounded-lg p-4">
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
          Notification Preferences
        </h2>
        <div className="space-y-3">
          {[
            { key: "emailAlerts", label: "Email Alerts" },
            { key: "slackIntegration", label: "Slack Integration" },
            { key: "pagerDuty", label: "PagerDuty" },
          ].map(({ key, label }) => (
            <div key={key} className="flex items-center justify-between">
              <span className="text-xs text-on-surface">{label}</span>
              <button
                data-testid={`toggle-${key}`}
                onClick={() =>
                  setNotifications((prev) => ({
                    ...prev,
                    [key]: !prev[key as keyof typeof prev],
                  }))
                }
                className={`w-9 h-5 rounded-full transition-colors relative ${
                  notifications[key as keyof typeof notifications]
                    ? "bg-secondary"
                    : "bg-surface-container-high"
                }`}
              >
                <span
                  className={`absolute top-0.5 w-4 h-4 rounded-full bg-surface transition-transform ${
                    notifications[key as keyof typeof notifications]
                      ? "translate-x-4"
                      : "translate-x-0.5"
                  }`}
                />
              </button>
            </div>
          ))}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-2">
            <div>
              <label className="text-[10px] font-medium tracking-wider uppercase text-on-surface-variant block mb-1">
                Error Rate Alert Threshold (%)
              </label>
              <input
                data-testid="alert-threshold-error"
                type="number"
                value={notifications.alertThresholdError}
                onChange={(e) =>
                  setNotifications((prev) => ({
                    ...prev,
                    alertThresholdError: parseInt(e.target.value) || 0,
                  }))
                }
                className="w-full bg-surface-container text-on-surface text-xs font-mono px-3 py-2 rounded-lg outline-none focus:ring-1 focus:ring-primary/30"
              />
            </div>
            <div>
              <label className="text-[10px] font-medium tracking-wider uppercase text-on-surface-variant block mb-1">
                Latency Alert Threshold (ms)
              </label>
              <input
                data-testid="alert-threshold-latency"
                type="number"
                value={notifications.alertThresholdLatency}
                onChange={(e) =>
                  setNotifications((prev) => ({
                    ...prev,
                    alertThresholdLatency: parseInt(e.target.value) || 0,
                  }))
                }
                className="w-full bg-surface-container text-on-surface text-xs font-mono px-3 py-2 rounded-lg outline-none focus:ring-1 focus:ring-primary/30"
              />
            </div>
          </div>
        </div>
      </div>

      {/* User Profile */}
      <div className="bg-surface-container-low rounded-lg p-4">
        <h2 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
          User Profile
        </h2>
        <div className="flex items-center gap-4">
          <div className="w-12 h-12 rounded-lg bg-primary-container/20 flex items-center justify-center text-lg font-bold text-primary">
            SE
          </div>
          <div>
            <div className="text-sm font-medium text-on-surface">SRE Engineering Team</div>
            <div className="text-xs text-on-surface-variant">sre@acme.dev</div>
            <div className="text-[10px] text-on-surface-variant mt-0.5 font-mono">
              Role: Site Reliability Engineer | Region: US-EAST
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
