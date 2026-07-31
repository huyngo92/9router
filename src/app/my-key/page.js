"use client";

import { useState, useEffect, useCallback, useRef } from "react";
import { Card, Button, Input, Badge } from "@/shared/components";

function fmtCost(n) {
  return `$${(n || 0).toFixed(4)}`;
}

export default function MyKeyPage() {
  const [key, setKey] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [data, setData] = useState(null);
  const lastCheckedKey = useRef("");

  const fetchUsage = useCallback(async (keyValue, { silent = false } = {}) => {
    if (!keyValue) return;
    if (!silent) { setLoading(true); setError(""); setData(null); }
    try {
      const res = await fetch("/api/my-key/usage", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ key: keyValue }),
      });
      const json = await res.json();
      if (!res.ok) {
        if (!silent) setError(json.error || "Failed to look up key");
        return;
      }
      setData(json);
    } catch {
      if (!silent) setError("Network error");
    } finally {
      if (!silent) setLoading(false);
    }
  }, []);

  async function handleCheck(e) {
    e.preventDefault();
    if (!key.trim()) return;
    lastCheckedKey.current = key.trim();
    await fetchUsage(lastCheckedKey.current);
  }

  // Re-fetch on tab focus so "today spent" doesn't look stuck at yesterday's
  // value if the page was left open across a day rollover — silent (no spinner/flicker).
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === "visible" && lastCheckedKey.current) {
        fetchUsage(lastCheckedKey.current, { silent: true });
      }
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, [fetchUsage]);

  return (
    <div className="min-h-screen bg-background flex flex-col items-center py-16 px-4">
      <div className="w-full max-w-2xl space-y-6">
        <div className="text-center space-y-1">
          <h1 className="text-2xl font-semibold text-text-main">Check My API Key</h1>
          <p className="text-sm text-text-muted">Enter your API key to view usage history and remaining quota.</p>
        </div>

        <Card className="p-6">
          <form onSubmit={handleCheck} className="flex gap-2">
            <Input
              type="password"
              placeholder="sk-..."
              value={key}
              onChange={(e) => setKey(e.target.value)}
              className="flex-1"
            />
            <Button type="submit" variant="primary" disabled={loading}>
              {loading ? "Checking..." : "Check"}
            </Button>
          </form>
          {error && <p className="text-sm text-red-500 mt-3">{error}</p>}
        </Card>

        {data && (
          <>
            <Card className="p-6 space-y-4">
              <div className="flex items-center justify-between">
                <h2 className="text-lg font-semibold text-text-main">{data.name || "API Key"}</h2>
                <Badge variant={data.isActive ? "success" : "error"}>
                  {data.isActive ? "Active" : "Disabled"}
                </Badge>
              </div>
              {data.groupName && <p className="text-sm text-text-muted">Group: {data.groupName}</p>}

              <div className="grid grid-cols-2 gap-4 pt-2">
                <div>
                  <p className="text-xs text-text-muted uppercase tracking-wide">Today spent</p>
                  <p className="text-lg font-medium text-text-main">
                    {fmtCost(data.todaySpentUsd)}
                    {data.dailyQuotaUsd ? <span className="text-sm text-text-muted"> / {fmtCost(data.dailyQuotaUsd)}</span> : null}
                  </p>
                </div>
                <div>
                  <p className="text-xs text-text-muted uppercase tracking-wide">This month spent</p>
                  <p className="text-lg font-medium text-text-main">
                    {fmtCost(data.monthSpentUsd)}
                    {data.monthlyQuotaUsd ? <span className="text-sm text-text-muted"> / {fmtCost(data.monthlyQuotaUsd)}</span> : null}
                  </p>
                </div>
                <div>
                  <p className="text-xs text-text-muted uppercase tracking-wide">Rate limit</p>
                  <p className="text-lg font-medium text-text-main">
                    {data.rateLimitPerMinute ? `${data.rateLimitPerMinute} req/min` : "Unlimited"}
                  </p>
                </div>
                <div>
                  <p className="text-xs text-text-muted uppercase tracking-wide">Allowed providers</p>
                  <p className="text-lg font-medium text-text-main">
                    {data.allowedProviders?.length ? data.allowedProviders.join(", ") : "All"}
                  </p>
                </div>
              </div>

              <div className="pt-2 border-t border-border-subtle text-sm text-text-muted">
                Lifetime: {data.lifetime.requests} requests · {fmtCost(data.lifetime.cost)}
              </div>
            </Card>

            <Card className="p-6">
              <h3 className="text-sm font-semibold text-text-main mb-3">Recent requests</h3>
              <div className="space-y-1 max-h-96 overflow-y-auto">
                {data.recent.length === 0 && (
                  <p className="text-sm text-text-muted">No requests yet.</p>
                )}
                {data.recent.map((r, i) => (
                  <div key={i} className="flex items-center justify-between text-sm py-1.5 border-b border-border-subtle last:border-0">
                    <div className="flex flex-col">
                      <span className="text-text-main">{r.model} <span className="text-text-muted">({r.provider})</span></span>
                      <span className="text-xs text-text-muted">{new Date(r.timestamp).toLocaleString()}</span>
                    </div>
                    <span className="text-text-muted">{fmtCost(r.cost)}</span>
                  </div>
                ))}
              </div>
            </Card>
          </>
        )}
      </div>
    </div>
  );
}
