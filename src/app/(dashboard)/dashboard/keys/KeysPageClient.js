"use client";

import { useState, useEffect } from "react";
import PropTypes from "prop-types";
import Link from "next/link";
import { Card, Button, Input, Modal, Toggle, Badge } from "@/shared/components";
import { AI_PROVIDERS } from "@/shared/constants/providers";
import { useCopyToClipboard } from "@/shared/hooks/useCopyToClipboard";

const providerOptions = Object.values(AI_PROVIDERS).filter((p) => !p.hidden);

function fmtCost(n) {
  if (!n) return "$0";
  return `$${Number(n).toFixed(4)}`;
}

function QuotaPct({ pct }) {
  if (pct === null || pct === undefined) return <span className="text-text-muted text-xs">—</span>;
  const color = pct >= 90 ? "text-red-500" : pct >= 70 ? "text-amber-500" : "text-green-600";
  return (
    <div className="flex items-center gap-1.5 min-w-[80px]">
      <div className="flex-1 h-1.5 rounded-full bg-surface-2 overflow-hidden">
        <div
          className={`h-full rounded-full ${pct >= 90 ? "bg-red-500" : pct >= 70 ? "bg-amber-500" : "bg-green-500"}`}
          style={{ width: `${pct}%` }}
        />
      </div>
      <span className={`text-xs font-medium ${color}`}>{pct.toFixed(0)}%</span>
    </div>
  );
}
QuotaPct.propTypes = { pct: PropTypes.number };

function EditLimitsModal({ keyRecord, onSave, onClose }) {
  const [groupName, setGroupName] = useState(keyRecord.groupName || "");
  const [rateLimit, setRateLimit] = useState(keyRecord.rateLimitPerMinute ?? "");
  const [dailyQuota, setDailyQuota] = useState(keyRecord.dailyQuotaUsd ?? "");
  const [monthlyQuota, setMonthlyQuota] = useState(keyRecord.monthlyQuotaUsd ?? "");
  const [allowedProviders, setAllowedProviders] = useState(keyRecord.allowedProviders || []);

  const handleSave = () => {
    onSave({
      groupName: groupName || null,
      rateLimitPerMinute: rateLimit !== "" ? Number(rateLimit) : null,
      dailyQuotaUsd: dailyQuota !== "" ? Number(dailyQuota) : null,
      monthlyQuotaUsd: monthlyQuota !== "" ? Number(monthlyQuota) : null,
      allowedProviders,
    });
  };

  return (
    <div className="flex flex-col gap-4">
      <Input
        label="Group / Department"
        value={groupName}
        onChange={(e) => setGroupName(e.target.value)}
        placeholder="Engineering"
      />
      <div className="grid grid-cols-3 gap-2">
        <Input label="Rate limit (req/min)" type="number" min="0" value={rateLimit}
          onChange={(e) => setRateLimit(e.target.value)} placeholder="Unlimited" />
        <Input label="Daily quota ($)" type="number" min="0" step="0.01" value={dailyQuota}
          onChange={(e) => setDailyQuota(e.target.value)} placeholder="Unlimited" />
        <Input label="Monthly quota ($)" type="number" min="0" step="0.01" value={monthlyQuota}
          onChange={(e) => setMonthlyQuota(e.target.value)} placeholder="Unlimited" />
      </div>
      <div>
        <p className="text-sm font-medium mb-2">Allowed providers (empty = all)</p>
        <div className="flex flex-wrap gap-1.5 max-h-32 overflow-y-auto">
          {providerOptions.map((p) => {
            const active = allowedProviders.includes(p.id);
            return (
              <button key={p.id} type="button"
                onClick={() => setAllowedProviders((prev) => active ? prev.filter((x) => x !== p.id) : [...prev, p.id])}
                className={`px-2.5 py-1 rounded-full text-xs font-medium border transition-colors ${active ? "bg-primary text-white border-primary" : "border-border-subtle text-text-muted hover:text-text-main"}`}
              >
                {p.name || p.id}
              </button>
            );
          })}
        </div>
      </div>
      <div className="flex gap-2">
        <Button onClick={handleSave} fullWidth>Save</Button>
        <Button onClick={onClose} variant="ghost" fullWidth>Cancel</Button>
      </div>
    </div>
  );
}
EditLimitsModal.propTypes = {
  keyRecord: PropTypes.object.isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};

export default function KeysPageClient() {
  const [keys, setKeys] = useState([]);
  const [stats, setStats] = useState(null);
  const [loading, setLoading] = useState(true);
  const [editingKey, setEditingKey] = useState(null);
  const [visibleKeys, setVisibleKeys] = useState(new Set());
  const [filterGroup, setFilterGroup] = useState("");
  const { copied, copy } = useCopyToClipboard();

  useEffect(() => {
    fetchAll();
    // Re-fetch when the tab regains focus — covers "left open overnight" so
    // daily quota % doesn't look stuck at yesterday's value until a manual reload.
    const onVisible = () => { if (document.visibilityState === "visible") fetchAll(); };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, []);

  async function fetchAll() {
    setLoading(true);
    try {
      const [keysRes, statsRes] = await Promise.all([
        fetch("/api/keys"),
        fetch("/api/keys/usage-stats?days=30"),
      ]);
      const keysData = await keysRes.json();
      const statsData = statsRes.ok ? await statsRes.json() : null;
      if (keysRes.ok) setKeys(keysData.keys || []);
      if (statsData) setStats(statsData);
    } finally {
      setLoading(false);
    }
  }

  async function handleToggle(id, isActive) {
    await fetch(`/api/keys/${id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ isActive }),
    });
    setKeys((prev) => prev.map((k) => k.id === id ? { ...k, isActive } : k));
  }

  async function handleSaveLimits(id, patch) {
    const res = await fetch(`/api/keys/${id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(patch),
    });
    if (res.ok) {
      const data = await res.json();
      setKeys((prev) => prev.map((k) => k.id === id ? data.key : k));
    }
    setEditingKey(null);
    fetchAll(); // refresh stats too
  }

  const statsMap = Object.fromEntries((stats?.keyStats || []).map((s) => [s.id, s]));

  const groups = [...new Set(keys.map((k) => k.groupName).filter(Boolean))];
  const filteredKeys = filterGroup ? keys.filter((k) => k.groupName === filterGroup) : keys;

  const maskKey = (k) => k ? k.slice(0, 6) + "•".repeat(Math.max(0, k.length - 10)) + k.slice(-4) : "";

  if (loading) {
    return (
      <div className="flex flex-col gap-4">
        {[1,2,3].map((i) => (
          <div key={i} className="h-16 rounded-xl bg-surface-2 animate-pulse" />
        ))}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-text-main flex items-center gap-2">
            <span className="material-symbols-outlined text-primary">vpn_key</span>
            API Keys
          </h1>
          <p className="text-sm text-text-muted mt-0.5">{keys.length} key{keys.length !== 1 ? "s" : ""} · manage limits and quotas</p>
        </div>
        <div className="flex items-center gap-2">
          <Link href="/dashboard/keys/usage">
            <Button variant="secondary" icon="bar_chart">Usage Charts</Button>
          </Link>
          <Link href="/dashboard/endpoint">
            <Button variant="ghost" icon="add">Create Key</Button>
          </Link>
        </div>
      </div>

      {/* Group filter */}
      {groups.length > 0 && (
        <div className="flex items-center gap-2 flex-wrap">
          <button
            onClick={() => setFilterGroup("")}
            className={`px-3 py-1 rounded-full text-xs font-medium border transition-colors ${!filterGroup ? "bg-primary text-white border-primary" : "border-border-subtle text-text-muted hover:text-text-main"}`}
          >
            All
          </button>
          {groups.map((g) => (
            <button key={g}
              onClick={() => setFilterGroup(g === filterGroup ? "" : g)}
              className={`px-3 py-1 rounded-full text-xs font-medium border transition-colors ${filterGroup === g ? "bg-primary text-white border-primary" : "border-border-subtle text-text-muted hover:text-text-main"}`}
            >
              {g}
            </button>
          ))}
        </div>
      )}

      {/* Table */}
      <Card>
        {filteredKeys.length === 0 ? (
          <div className="text-center py-12">
            <span className="material-symbols-outlined text-[40px] text-text-muted mb-3 block">vpn_key_off</span>
            <p className="text-text-muted text-sm">No API keys found.</p>
            <Link href="/dashboard/endpoint" className="mt-3 inline-block">
              <Button icon="add">Create Key</Button>
            </Link>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border-subtle text-left">
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Key</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Group</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Rate Limit</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Daily Quota</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Monthly Quota</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Providers</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">This month</th>
                  <th className="pb-2 pr-4 text-xs font-semibold text-text-muted uppercase tracking-wide">Status</th>
                  <th className="pb-2 text-xs font-semibold text-text-muted uppercase tracking-wide"></th>
                </tr>
              </thead>
              <tbody>
                {filteredKeys.map((key) => {
                  const s = statsMap[key.id];
                  const isVisible = visibleKeys.has(key.id);
                  return (
                    <tr key={key.id} className={`border-b border-border-subtle/50 last:border-0 hover:bg-surface-2/50 transition-colors ${key.isActive === false ? "opacity-60" : ""}`}>
                      {/* Key name + value */}
                      <td className="py-3 pr-4">
                        <p className="font-medium text-text-main">{key.name}</p>
                        <div className="flex items-center gap-1 mt-0.5">
                          <code className="text-xs text-text-muted font-mono">
                            {isVisible ? key.key : maskKey(key.key)}
                          </code>
                          <button onClick={() => setVisibleKeys((prev) => { const n = new Set(prev); n.has(key.id) ? n.delete(key.id) : n.add(key.id); return n; })}
                            className="p-0.5 text-text-muted hover:text-primary transition-colors">
                            <span className="material-symbols-outlined text-[13px]">{isVisible ? "visibility_off" : "visibility"}</span>
                          </button>
                          <button onClick={() => copy(key.key, key.id)}
                            className="p-0.5 text-text-muted hover:text-primary transition-colors">
                            <span className="material-symbols-outlined text-[13px]">{copied === key.id ? "check" : "content_copy"}</span>
                          </button>
                        </div>
                        <p className="text-xs text-text-muted/60 mt-0.5">{new Date(key.createdAt).toLocaleDateString()}</p>
                      </td>

                      {/* Group */}
                      <td className="py-3 pr-4">
                        {key.groupName
                          ? <Badge size="sm" variant="primary">{key.groupName}</Badge>
                          : <span className="text-text-muted text-xs">—</span>}
                      </td>

                      {/* Rate limit */}
                      <td className="py-3 pr-4 text-text-muted">
                        {key.rateLimitPerMinute ? `${key.rateLimitPerMinute}/min` : "—"}
                      </td>

                      {/* Daily quota */}
                      <td className="py-3 pr-4">
                        {key.dailyQuotaUsd ? (
                          <div className="flex flex-col gap-1">
                            <span className="text-text-main">${key.dailyQuotaUsd}</span>
                            {s?.dailyQuotaPct !== null && <QuotaPct pct={s?.dailyQuotaPct} />}
                            {s && <span className="text-xs text-text-muted">{fmtCost(s.todayCost)} today</span>}
                          </div>
                        ) : <span className="text-text-muted text-xs">Unlimited</span>}
                      </td>

                      {/* Monthly quota */}
                      <td className="py-3 pr-4">
                        {key.monthlyQuotaUsd ? (
                          <div className="flex flex-col gap-1">
                            <span className="text-text-main">${key.monthlyQuotaUsd}</span>
                            {s?.monthlyQuotaPct !== null && <QuotaPct pct={s?.monthlyQuotaPct} />}
                            {s && <span className="text-xs text-text-muted">{fmtCost(s.monthCost)} this mo</span>}
                          </div>
                        ) : <span className="text-text-muted text-xs">Unlimited</span>}
                      </td>

                      {/* Providers */}
                      <td className="py-3 pr-4">
                        {key.allowedProviders?.length > 0
                          ? <span className="text-xs text-text-muted">{key.allowedProviders.join(", ")}</span>
                          : <span className="text-xs text-text-muted">All</span>}
                      </td>

                      {/* This month usage */}
                      <td className="py-3 pr-4">
                        {s ? (
                          <div>
                            <span className="font-medium text-text-main">{fmtCost(s.monthCost)}</span>
                            <span className="text-xs text-text-muted block">{s.monthReqs} reqs</span>
                          </div>
                        ) : <span className="text-text-muted text-xs">—</span>}
                      </td>

                      {/* Status toggle */}
                      <td className="py-3 pr-4">
                        <div className="flex items-center gap-2">
                          <Toggle
                            size="sm"
                            checked={key.isActive ?? true}
                            onChange={(checked) => handleToggle(key.id, checked)}
                          />
                          {key.isActive === false && <span className="text-xs text-orange-500">Paused</span>}
                        </div>
                      </td>

                      {/* Edit */}
                      <td className="py-3">
                        <button
                          onClick={() => setEditingKey(key)}
                          className="p-1.5 hover:bg-black/5 dark:hover:bg-white/5 rounded text-text-muted hover:text-primary transition-colors"
                          title="Edit limits"
                        >
                          <span className="material-symbols-outlined text-[18px]">tune</span>
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {/* Edit limits modal */}
      <Modal
        isOpen={!!editingKey}
        title={`Edit Limits — ${editingKey?.name || ""}`}
        onClose={() => setEditingKey(null)}
      >
        {editingKey && (
          <EditLimitsModal
            keyRecord={editingKey}
            onSave={(patch) => handleSaveLimits(editingKey.id, patch)}
            onClose={() => setEditingKey(null)}
          />
        )}
      </Modal>
    </div>
  );
}
