"use client";

import { useState, useEffect } from "react";
import Link from "next/link";
import PropTypes from "prop-types";
import {
  BarChart, Bar, LineChart, Line, XAxis, YAxis, CartesianGrid,
  Tooltip, ResponsiveContainer, Legend,
} from "recharts";
import { Card, Button } from "@/shared/components";

const PALETTE = [
  "#6366f1", "#10b981", "#f59e0b", "#ef4444", "#3b82f6",
  "#ec4899", "#14b8a6", "#f97316", "#8b5cf6", "#84cc16",
];

function fmtCost(n) {
  if (!n) return "$0";
  if (n < 0.001) return `$${n.toFixed(6)}`;
  return `$${Number(n).toFixed(4)}`;
}

function fmtDate(d) {
  const dt = new Date(d);
  return `${dt.getMonth() + 1}/${dt.getDate()}`;
}

// ── Quota consumption progress bars ──────────────────────────────────────────
function QuotaBars({ keyStats }) {
  const withQuota = keyStats.filter(
    (k) => k.dailyQuotaPct !== null || k.monthlyQuotaPct !== null
  );
  if (withQuota.length === 0)
    return <p className="text-sm text-text-muted">No quota limits set on any key.</p>;

  return (
    <div className="flex flex-col gap-4">
      {withQuota.map((k) => (
        <div key={k.id}>
          <div className="flex items-center justify-between mb-1">
            <span className="text-sm font-medium text-text-main">{k.name}</span>
            {k.groupName && (
              <span className="text-xs px-2 py-0.5 rounded-full bg-primary/10 text-primary">{k.groupName}</span>
            )}
          </div>
          {k.dailyQuotaPct !== null && (
            <div className="mb-1.5">
              <div className="flex justify-between text-xs text-text-muted mb-0.5">
                <span>Daily: {fmtCost(k.todayCost)} / ${k.dailyQuotaUsd}</span>
                <span>{k.dailyQuotaPct.toFixed(1)}%</span>
              </div>
              <div className="h-2 rounded-full bg-surface-2 overflow-hidden">
                <div
                  className={`h-full rounded-full transition-all ${k.dailyQuotaPct >= 90 ? "bg-red-500" : k.dailyQuotaPct >= 70 ? "bg-amber-500" : "bg-green-500"}`}
                  style={{ width: `${k.dailyQuotaPct}%` }}
                />
              </div>
            </div>
          )}
          {k.monthlyQuotaPct !== null && (
            <div>
              <div className="flex justify-between text-xs text-text-muted mb-0.5">
                <span>Monthly: {fmtCost(k.monthCost)} / ${k.monthlyQuotaUsd}</span>
                <span>{k.monthlyQuotaPct.toFixed(1)}%</span>
              </div>
              <div className="h-2 rounded-full bg-surface-2 overflow-hidden">
                <div
                  className={`h-full rounded-full transition-all ${k.monthlyQuotaPct >= 90 ? "bg-red-500" : k.monthlyQuotaPct >= 70 ? "bg-amber-500" : "bg-indigo-500"}`}
                  style={{ width: `${k.monthlyQuotaPct}%` }}
                />
              </div>
            </div>
          )}
        </div>
      ))}
    </div>
  );
}
QuotaBars.propTypes = { keyStats: PropTypes.array.isRequired };

// ── Top keys table ────────────────────────────────────────────────────────────
function TopKeysTable({ topKeys }) {
  if (!topKeys?.length)
    return <p className="text-sm text-text-muted">No usage data yet.</p>;
  return (
    <div className="flex flex-col gap-1">
      {topKeys.map((k, i) => (
        <div key={k.id} className="flex items-center gap-3 py-2 border-b border-border-subtle/50 last:border-0">
          <span className="text-sm font-bold text-text-muted w-5 text-right">{i + 1}</span>
          <div className="flex-1 min-w-0">
            <p className="text-sm font-medium text-text-main truncate">{k.name}</p>
            {k.groupName && <p className="text-xs text-text-muted">{k.groupName}</p>}
          </div>
          <div className="text-right">
            <p className="text-sm font-semibold text-text-main">{fmtCost(k.monthCost)}</p>
            <p className="text-xs text-text-muted">{k.monthReqs} reqs</p>
          </div>
        </div>
      ))}
    </div>
  );
}
TopKeysTable.propTypes = { topKeys: PropTypes.array };

// ── Group rollup bar chart ────────────────────────────────────────────────────
function GroupRollupChart({ groupRollup }) {
  if (!groupRollup?.length)
    return <p className="text-sm text-text-muted">No group data.</p>;
  const data = groupRollup.map((g) => ({
    name: g.groupName,
    "This month": g.monthCost,
    Today: g.todayCost,
  }));
  return (
    <ResponsiveContainer width="100%" height={180}>
      <BarChart data={data} margin={{ top: 4, right: 8, left: 0, bottom: 4 }}>
        <CartesianGrid strokeDasharray="3 3" stroke="var(--color-border-subtle)" />
        <XAxis dataKey="name" tick={{ fontSize: 11, fill: "var(--color-text-muted)" }} />
        <YAxis tickFormatter={(v) => `$${v.toFixed(3)}`} tick={{ fontSize: 10, fill: "var(--color-text-muted)" }} width={60} />
        <Tooltip formatter={(v) => fmtCost(v)} contentStyle={{ background: "var(--color-surface)", border: "1px solid var(--color-border)", borderRadius: "8px", fontSize: "12px" }} />
        <Legend wrapperStyle={{ fontSize: "12px" }} />
        <Bar dataKey="This month" fill="#6366f1" radius={[3, 3, 0, 0]} />
        <Bar dataKey="Today" fill="#10b981" radius={[3, 3, 0, 0]} />
      </BarChart>
    </ResponsiveContainer>
  );
}
GroupRollupChart.propTypes = { groupRollup: PropTypes.array };

// ── Daily cost line chart (multi-key) ────────────────────────────────────────
function DailyChart({ dateLabels, keyStats, dailySeries, selectedIds }) {
  const visibleKeys = keyStats.filter((k) => selectedIds.has(k.id));
  if (!dateLabels?.length || !visibleKeys.length)
    return <p className="text-sm text-text-muted py-8 text-center">Select at least one key to view the chart.</p>;

  const chartData = dateLabels.map((date) => {
    const entry = { date: fmtDate(date) };
    for (const k of visibleKeys) {
      entry[k.name] = dailySeries?.[k.id]?.[date]?.cost || 0;
    }
    return entry;
  });

  return (
    <ResponsiveContainer width="100%" height={220}>
      <LineChart data={chartData} margin={{ top: 4, right: 8, left: 0, bottom: 4 }}>
        <CartesianGrid strokeDasharray="3 3" stroke="var(--color-border-subtle)" />
        <XAxis dataKey="date" tick={{ fontSize: 11, fill: "var(--color-text-muted)" }} />
        <YAxis tickFormatter={(v) => `$${v.toFixed(4)}`} tick={{ fontSize: 10, fill: "var(--color-text-muted)" }} width={72} />
        <Tooltip formatter={(v) => fmtCost(v)} contentStyle={{ background: "var(--color-surface)", border: "1px solid var(--color-border)", borderRadius: "8px", fontSize: "12px" }} />
        <Legend wrapperStyle={{ fontSize: "12px" }} />
        {visibleKeys.map((k, i) => (
          <Line key={k.id} type="monotone" dataKey={k.name}
            stroke={PALETTE[i % PALETTE.length]} strokeWidth={2} dot={false} />
        ))}
      </LineChart>
    </ResponsiveContainer>
  );
}
DailyChart.propTypes = {
  dateLabels: PropTypes.array,
  keyStats: PropTypes.array.isRequired,
  dailySeries: PropTypes.object,
  selectedIds: PropTypes.instanceOf(Set).isRequired,
};

// ── Main page ─────────────────────────────────────────────────────────────────
export default function KeyUsageClient() {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [days, setDays] = useState(30);
  const [selectedIds, setSelectedIds] = useState(new Set());

  useEffect(() => {
    fetchStats();
  }, [days]);

  useEffect(() => {
    // Re-fetch when the tab regains focus — same staleness fix as the keys table page.
    const onVisible = () => { if (document.visibilityState === "visible") fetchStats(); };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, [days]);

  async function fetchStats() {
    setLoading(true);
    try {
      const res = await fetch(`/api/keys/usage-stats?days=${days}`);
      if (res.ok) {
        const json = await res.json();
        setData(json);
        // Default: select top 5 keys by month cost
        const top5 = [...(json.keyStats || [])].sort((a, b) => b.monthCost - a.monthCost).slice(0, 5);
        setSelectedIds((prev) => prev.size > 0 ? prev : new Set(top5.map((k) => k.id)));
      }
    } finally {
      setLoading(false);
    }
  }

  const toggleKey = (id) => setSelectedIds((prev) => {
    const next = new Set(prev);
    next.has(id) ? next.delete(id) : next.add(id);
    return next;
  });

  return (
    <div className="flex flex-col gap-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-text-main flex items-center gap-2">
            <span className="material-symbols-outlined text-primary">bar_chart</span>
            Key Usage
          </h1>
          <p className="text-sm text-text-muted mt-0.5">Cost and quota consumption per API key</p>
        </div>
        <div className="flex items-center gap-2">
          <Link href="/dashboard/keys">
            <Button variant="ghost" icon="vpn_key">Manage Keys</Button>
          </Link>
          {/* Days selector */}
          <div className="flex rounded-lg border border-border overflow-hidden text-sm">
            {[7, 14, 30].map((d) => (
              <button key={d} onClick={() => setDays(d)}
                className={`px-3 py-1.5 transition-colors ${days === d ? "bg-primary text-white" : "text-text-muted hover:bg-surface-2"}`}>
                {d}d
              </button>
            ))}
          </div>
        </div>
      </div>

      {loading ? (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {[1,2,3,4].map((i) => <div key={i} className="h-48 rounded-xl bg-surface-2 animate-pulse" />)}
        </div>
      ) : !data ? (
        <Card><p className="text-text-muted text-sm">Failed to load usage data.</p></Card>
      ) : (
        <>
          {/* Key selector for daily chart */}
          {data.keyStats?.length > 0 && (
            <Card>
              <h2 className="text-sm font-semibold text-text-main mb-3">
                Daily Cost — last {days} days
                <span className="text-text-muted font-normal ml-2 text-xs">click keys to toggle</span>
              </h2>
              <div className="flex flex-wrap gap-1.5 mb-4">
                {data.keyStats.map((k, i) => {
                  const active = selectedIds.has(k.id);
                  return (
                    <button key={k.id} onClick={() => toggleKey(k.id)}
                      style={active ? { background: PALETTE[i % PALETTE.length], borderColor: PALETTE[i % PALETTE.length], color: "#fff" } : {}}
                      className={`px-2.5 py-1 rounded-full text-xs font-medium border transition-colors ${!active ? "border-border-subtle text-text-muted hover:text-text-main" : ""}`}>
                      {k.name}
                    </button>
                  );
                })}
              </div>
              <DailyChart
                dateLabels={data.dateLabels}
                keyStats={data.keyStats}
                dailySeries={data.dailySeries}
                selectedIds={selectedIds}
              />
            </Card>
          )}

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {/* Quota consumption */}
            <Card>
              <h2 className="text-sm font-semibold text-text-main mb-4">Quota Consumption</h2>
              <QuotaBars keyStats={data.keyStats || []} />
            </Card>

            {/* Top keys */}
            <Card>
              <h2 className="text-sm font-semibold text-text-main mb-4">Top Keys — this month</h2>
              <TopKeysTable topKeys={data.topKeys} />
            </Card>
          </div>

          {/* Group rollup */}
          {data.groupRollup?.filter((g) => g.groupName !== "(no group)").length > 0 && (
            <Card>
              <h2 className="text-sm font-semibold text-text-main mb-4">Cost by Department / Group</h2>
              <GroupRollupChart groupRollup={data.groupRollup} />
            </Card>
          )}

          {/* Summary totals */}
          {data.keyStats?.length > 0 && (
            <Card>
              <h2 className="text-sm font-semibold text-text-main mb-4">All Keys — this month summary</h2>
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border-subtle text-left">
                      <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Key</th>
                      <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Group</th>
                      <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Today</th>
                      <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">This month</th>
                      <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Lifetime</th>
                      <th className="pb-2 text-xs font-semibold text-text-muted uppercase tracking-wide">Quota %</th>
                    </tr>
                  </thead>
                  <tbody>
                    {[...data.keyStats].sort((a, b) => b.monthCost - a.monthCost).map((k) => (
                      <tr key={k.id} className="border-b border-border-subtle/50 last:border-0 hover:bg-surface-2/30">
                        <td className="py-2 pr-4 font-medium text-text-main">{k.name}</td>
                        <td className="py-2 pr-4 text-text-muted text-xs">{k.groupName || "—"}</td>
                        <td className="py-2 pr-4 text-text-main">{fmtCost(k.todayCost)}</td>
                        <td className="py-2 pr-4 text-text-main font-medium">{fmtCost(k.monthCost)}</td>
                        <td className="py-2 pr-4 text-text-muted">{fmtCost(k.lifetimeCost)}</td>
                        <td className="py-2">
                          <div className="text-xs text-text-muted space-y-0.5">
                            {k.dailyQuotaPct !== null && (
                              <div className="flex items-center gap-1.5">
                                <span>Day:</span>
                                <div className="w-16 h-1.5 rounded-full bg-surface-2 overflow-hidden">
                                  <div className={`h-full rounded-full ${k.dailyQuotaPct >= 90 ? "bg-red-500" : "bg-green-500"}`} style={{ width: `${k.dailyQuotaPct}%` }} />
                                </div>
                                <span>{k.dailyQuotaPct.toFixed(0)}%</span>
                              </div>
                            )}
                            {k.monthlyQuotaPct !== null && (
                              <div className="flex items-center gap-1.5">
                                <span>Mo:</span>
                                <div className="w-16 h-1.5 rounded-full bg-surface-2 overflow-hidden">
                                  <div className={`h-full rounded-full ${k.monthlyQuotaPct >= 90 ? "bg-red-500" : "bg-indigo-500"}`} style={{ width: `${k.monthlyQuotaPct}%` }} />
                                </div>
                                <span>{k.monthlyQuotaPct.toFixed(0)}%</span>
                              </div>
                            )}
                            {k.dailyQuotaPct === null && k.monthlyQuotaPct === null && "—"}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Card>
          )}
        </>
      )}
    </div>
  );
}
