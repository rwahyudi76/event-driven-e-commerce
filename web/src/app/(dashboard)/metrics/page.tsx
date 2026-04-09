"use client";

import {
  ResponsiveContainer,
  LineChart,
  Line,
  XAxis,
  YAxis,
  Tooltip,
  AreaChart,
  Area,
  BarChart,
  Bar,
} from "recharts";

const timeLabels = ["00:00", "02:00", "04:00", "06:00", "08:00", "10:00", "12:00", "14:00"];

const requestRateData = timeLabels.map((time, i) => ({
  time,
  rate: [8200, 6400, 4800, 5200, 9800, 11200, 12600, 12842][i],
}));

const latencyData = timeLabels.map((time, i) => ({
  time,
  p50: [85, 82, 78, 80, 92, 98, 105, 102][i],
  p95: [180, 175, 165, 170, 200, 215, 230, 225][i],
  p99: [420, 400, 380, 390, 480, 520, 560, 545][i],
}));

const errorRateData = timeLabels.map((time, i) => ({
  time,
  rate: [0.018, 0.015, 0.012, 0.014, 0.022, 0.028, 0.032, 0.024][i],
}));

const queueDepthData = timeLabels.map((time, i) => ({
  time,
  orders: [800, 600, 450, 500, 1000, 1150, 1300, 1204][i],
  payments: [200, 150, 100, 120, 280, 320, 350, 328][i],
  notifications: [50, 40, 30, 35, 70, 80, 95, 89][i],
}));

const tooltipStyle = {
  contentStyle: {
    background: "#262a30",
    border: "none",
    borderRadius: "0.25rem",
    fontSize: 11,
    color: "#e0e2ea",
  },
};

function ChartCard({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="bg-surface-container-low rounded-lg p-4">
      <h3 className="text-xs font-medium uppercase tracking-wider text-on-surface-variant mb-4">
        {title}
      </h3>
      <div className="h-52">{children}</div>
    </div>
  );
}

export default function MetricsPage() {
  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-on-surface">Prometheus Metrics</h1>
        <p className="text-xs text-on-surface-variant mt-0.5">
          System-wide request rate, latency percentiles, error rates, and queue depth
        </p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {/* Request Rate */}
        <ChartCard title="Request Rate (req/s)">
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={requestRateData}>
              <defs>
                <linearGradient id="reqGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#adc6ff" stopOpacity={0.3} />
                  <stop offset="100%" stopColor="#adc6ff" stopOpacity={0} />
                </linearGradient>
              </defs>
              <XAxis dataKey="time" tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <YAxis tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <Tooltip {...tooltipStyle} />
              <Area type="monotone" dataKey="rate" stroke="#adc6ff" fill="url(#reqGrad)" strokeWidth={1.5} isAnimationActive={false} />
            </AreaChart>
          </ResponsiveContainer>
        </ChartCard>

        {/* Latency Percentiles */}
        <ChartCard title="Latency Percentiles (ms)">
          <ResponsiveContainer width="100%" height="100%">
            <LineChart data={latencyData}>
              <XAxis dataKey="time" tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <YAxis tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <Tooltip {...tooltipStyle} />
              <Line type="monotone" dataKey="p50" stroke="#4edea3" strokeWidth={1.5} dot={false} name="p50" isAnimationActive={false} />
              <Line type="monotone" dataKey="p95" stroke="#adc6ff" strokeWidth={1.5} dot={false} name="p95" isAnimationActive={false} />
              <Line type="monotone" dataKey="p99" stroke="#ffb3ad" strokeWidth={1.5} dot={false} name="p99" isAnimationActive={false} />
            </LineChart>
          </ResponsiveContainer>
        </ChartCard>

        {/* Error Rate */}
        <ChartCard title="Error Rate (%)">
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={errorRateData}>
              <defs>
                <linearGradient id="errGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#ffb4ab" stopOpacity={0.3} />
                  <stop offset="100%" stopColor="#ffb4ab" stopOpacity={0} />
                </linearGradient>
              </defs>
              <XAxis dataKey="time" tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <YAxis tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <Tooltip {...tooltipStyle} />
              <Area type="monotone" dataKey="rate" stroke="#ffb4ab" fill="url(#errGrad)" strokeWidth={1.5} isAnimationActive={false} />
            </AreaChart>
          </ResponsiveContainer>
        </ChartCard>

        {/* Queue Depth */}
        <ChartCard title="Queue Depth">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={queueDepthData}>
              <XAxis dataKey="time" tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <YAxis tick={{ fill: "#c2c6d6", fontSize: 10 }} axisLine={{ stroke: "#424754" }} tickLine={false} />
              <Tooltip {...tooltipStyle} />
              <Bar dataKey="orders" fill="#adc6ff" radius={[1, 1, 0, 0]} name="Orders" stackId="a" isAnimationActive={false} />
              <Bar dataKey="payments" fill="#4edea3" radius={[1, 1, 0, 0]} name="Payments" stackId="a" isAnimationActive={false} />
              <Bar dataKey="notifications" fill="#ffb3ad" radius={[1, 1, 0, 0]} name="Notifications" stackId="a" isAnimationActive={false} />
            </BarChart>
          </ResponsiveContainer>
        </ChartCard>
      </div>
    </div>
  );
}
