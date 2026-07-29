import { NextResponse } from "next/server";
import { getApiKeys } from "@/lib/localDb";
import { getAdapter } from "@/lib/db/driver.js";

export const dynamic = "force-dynamic";

// GET /api/keys/usage-stats
// Returns per-key usage aggregates for the dashboard:
//  - daily cost for last N days (for chart)
//  - today/month totals + quota % per key
//  - top keys by cost (last 30 days)
//  - group rollup (cost per groupName)
export async function GET(request) {
  try {
    const { searchParams } = new URL(request.url);
    const days = Math.min(parseInt(searchParams.get("days") || "30", 10), 90);

    const db = await getAdapter();
    const keys = await getApiKeys();

    const now = new Date();
    const startOfToday = new Date(now); startOfToday.setHours(0, 0, 0, 0);
    const startOfMonth = new Date(now); startOfMonth.setDate(1); startOfMonth.setHours(0, 0, 0, 0);
    const startOfRange = new Date(now);
    startOfRange.setDate(startOfRange.getDate() - days + 1);
    startOfRange.setHours(0, 0, 0, 0);

    // Daily cost per key for the date range
    // Returns rows: { apiKey, date (YYYY-MM-DD), cost }
    const dailyRows = db.all(
      `SELECT apiKey,
              strftime('%Y-%m-%d', timestamp) as date,
              COALESCE(SUM(cost), 0) as cost,
              COUNT(*) as requests
       FROM usageHistory
       WHERE timestamp >= ? AND apiKey IS NOT NULL AND apiKey != ''
       GROUP BY apiKey, date
       ORDER BY date ASC`,
      [startOfRange.toISOString()]
    );

    // Today + this month totals per key
    const todayRows = db.all(
      `SELECT apiKey, COALESCE(SUM(cost),0) as cost, COUNT(*) as requests
       FROM usageHistory WHERE timestamp >= ? AND apiKey IS NOT NULL AND apiKey != ''
       GROUP BY apiKey`,
      [startOfToday.toISOString()]
    );
    const monthRows = db.all(
      `SELECT apiKey, COALESCE(SUM(cost),0) as cost, COUNT(*) as requests
       FROM usageHistory WHERE timestamp >= ? AND apiKey IS NOT NULL AND apiKey != ''
       GROUP BY apiKey`,
      [startOfMonth.toISOString()]
    );

    // Lifetime totals per key
    const lifetimeRows = db.all(
      `SELECT apiKey, COALESCE(SUM(cost),0) as cost, COUNT(*) as requests
       FROM usageHistory WHERE apiKey IS NOT NULL AND apiKey != ''
       GROUP BY apiKey`
    );

    // Build lookup maps
    const todayMap = Object.fromEntries(todayRows.map((r) => [r.apiKey, r]));
    const monthMap = Object.fromEntries(monthRows.map((r) => [r.apiKey, r]));
    const lifetimeMap = Object.fromEntries(lifetimeRows.map((r) => [r.apiKey, r]));

    // Build per-key summary (join with key metadata)
    const keyStats = keys.map((k) => {
      const todayCost = todayMap[k.key]?.cost || 0;
      const monthCost = monthMap[k.key]?.cost || 0;
      const lifetimeCost = lifetimeMap[k.key]?.cost || 0;
      const lifetimeReqs = lifetimeMap[k.key]?.requests || 0;
      const todayReqs = todayMap[k.key]?.requests || 0;
      const monthReqs = monthMap[k.key]?.requests || 0;

      return {
        id: k.id,
        name: k.name,
        groupName: k.groupName || null,
        isActive: k.isActive,
        dailyQuotaUsd: k.dailyQuotaUsd || null,
        monthlyQuotaUsd: k.monthlyQuotaUsd || null,
        rateLimitPerMinute: k.rateLimitPerMinute || null,
        allowedProviders: k.allowedProviders || null,
        todayCost,
        monthCost,
        lifetimeCost,
        lifetimeReqs,
        todayReqs,
        monthReqs,
        dailyQuotaPct: k.dailyQuotaUsd ? Math.min(100, (todayCost / k.dailyQuotaUsd) * 100) : null,
        monthlyQuotaPct: k.monthlyQuotaUsd ? Math.min(100, (monthCost / k.monthlyQuotaUsd) * 100) : null,
      };
    });

    // Daily series keyed by keyId → { date → cost }
    // Map apiKey value → key record
    const keyByValue = Object.fromEntries(keys.map((k) => [k.key, k]));
    const dailySeries = {};
    for (const row of dailyRows) {
      const keyRecord = keyByValue[row.apiKey];
      if (!keyRecord) continue;
      if (!dailySeries[keyRecord.id]) dailySeries[keyRecord.id] = {};
      dailySeries[keyRecord.id][row.date] = { cost: row.cost, requests: row.requests };
    }

    // Generate date labels for the range
    const dateLabels = [];
    for (let i = 0; i < days; i++) {
      const d = new Date(startOfRange);
      d.setDate(d.getDate() + i);
      dateLabels.push(d.toISOString().slice(0, 10));
    }

    // Top keys by cost (last 30 days range)
    const topKeys = [...keyStats]
      .sort((a, b) => b.monthCost - a.monthCost)
      .slice(0, 10);

    // Group rollup
    const groupMap = {};
    for (const k of keyStats) {
      const g = k.groupName || "(no group)";
      if (!groupMap[g]) groupMap[g] = { groupName: g, todayCost: 0, monthCost: 0, lifetimeCost: 0, keyCount: 0 };
      groupMap[g].todayCost += k.todayCost;
      groupMap[g].monthCost += k.monthCost;
      groupMap[g].lifetimeCost += k.lifetimeCost;
      groupMap[g].keyCount += 1;
    }
    const groupRollup = Object.values(groupMap).sort((a, b) => b.monthCost - a.monthCost);

    return NextResponse.json({
      dateLabels,
      keyStats,
      dailySeries,
      topKeys,
      groupRollup,
    });
  } catch (error) {
    console.error("Error fetching key usage stats:", error);
    return NextResponse.json({ error: "Failed to fetch usage stats" }, { status: 500 });
  }
}
