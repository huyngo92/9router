import { v4 as uuidv4 } from "uuid";
import { getAdapter } from "../driver.js";
import { parseJson, stringifyJson } from "../helpers/jsonCol.js";

// Rate-limit counter kept in-memory only (per-minute window, process-local is fine —
// matches existing global._pendingRequests pattern in usageRepo.js; resets on restart,
// acceptable since it's a rolling 60s window anyway).
if (!global._rateLimitWindows) global._rateLimitWindows = {};
const rateLimitWindows = global._rateLimitWindows;

function rowToKey(row) {
  if (!row) return null;
  const data = parseJson(row.data, {}) || {};
  return {
    id: row.id,
    key: row.key,
    name: row.name,
    machineId: row.machineId,
    isActive: row.isActive === 1 || row.isActive === true,
    createdAt: row.createdAt,
    rateLimitPerMinute: data.rateLimitPerMinute ?? null,
    dailyQuotaUsd: data.dailyQuotaUsd ?? null,
    monthlyQuotaUsd: data.monthlyQuotaUsd ?? null,
    allowedProviders: Array.isArray(data.allowedProviders) ? data.allowedProviders : null, // null = all providers allowed
    groupName: data.groupName || null,
  };
}

function keyToData(k) {
  return {
    rateLimitPerMinute: k.rateLimitPerMinute ?? null,
    dailyQuotaUsd: k.dailyQuotaUsd ?? null,
    monthlyQuotaUsd: k.monthlyQuotaUsd ?? null,
    allowedProviders: k.allowedProviders ?? null,
    groupName: k.groupName ?? null,
  };
}

export async function getApiKeys() {
  const db = await getAdapter();
  const rows = db.all(`SELECT * FROM apiKeys ORDER BY createdAt ASC`);
  return rows.map(rowToKey);
}

export async function getApiKeyById(id) {
  const db = await getAdapter();
  const row = db.get(`SELECT * FROM apiKeys WHERE id = ?`, [id]);
  return rowToKey(row);
}

export async function getApiKeyByValue(key) {
  const db = await getAdapter();
  const row = db.get(`SELECT * FROM apiKeys WHERE key = ?`, [key]);
  return rowToKey(row);
}

export async function createApiKey(name, machineId, extra = {}) {
  if (!machineId) throw new Error("machineId is required");
  const db = await getAdapter();
  const { generateApiKeyWithMachine } = await import("@/shared/utils/apiKey");
  const result = generateApiKeyWithMachine(machineId);
  const apiKey = {
    id: uuidv4(),
    name,
    key: result.key,
    machineId,
    isActive: true,
    createdAt: new Date().toISOString(),
    rateLimitPerMinute: extra.rateLimitPerMinute ?? null,
    dailyQuotaUsd: extra.dailyQuotaUsd ?? null,
    monthlyQuotaUsd: extra.monthlyQuotaUsd ?? null,
    allowedProviders: extra.allowedProviders ?? null,
    groupName: extra.groupName || null,
  };
  db.run(
    `INSERT INTO apiKeys(id, key, name, machineId, isActive, data, createdAt) VALUES(?, ?, ?, ?, ?, ?, ?)`,
    [apiKey.id, apiKey.key, apiKey.name, apiKey.machineId, 1, stringifyJson(keyToData(apiKey)), apiKey.createdAt]
  );
  return apiKey;
}

export async function updateApiKey(id, data) {
  const db = await getAdapter();
  let result = null;
  db.transaction(() => {
    const row = db.get(`SELECT * FROM apiKeys WHERE id = ?`, [id]);
    if (!row) return;
    const merged = { ...rowToKey(row), ...data };
    db.run(
      `UPDATE apiKeys SET key = ?, name = ?, machineId = ?, isActive = ?, data = ? WHERE id = ?`,
      [merged.key, merged.name, merged.machineId, merged.isActive ? 1 : 0, stringifyJson(keyToData(merged)), id]
    );
    result = merged;
  });
  return result;
}

export async function deleteApiKey(id) {
  const db = await getAdapter();
  const res = db.run(`DELETE FROM apiKeys WHERE id = ?`, [id]);
  return (res?.changes ?? 0) > 0;
}

export async function validateApiKey(key) {
  const db = await getAdapter();
  const row = db.get(`SELECT isActive FROM apiKeys WHERE key = ?`, [key]);
  if (!row) return false;
  return row.isActive === 1 || row.isActive === true;
}

/**
 * In-memory sliding-window per-minute rate limiter.
 * @returns {{ allowed: boolean, retryAfterSec: number }}
 */
export function checkAndConsumeRateLimit(keyId, rateLimitPerMinute) {
  if (!rateLimitPerMinute || rateLimitPerMinute <= 0) return { allowed: true };
  const now = Date.now();
  const windowStart = Math.floor(now / 60000) * 60000;
  let w = rateLimitWindows[keyId];
  if (!w || w.windowStart !== windowStart) {
    w = { windowStart, count: 0 };
    rateLimitWindows[keyId] = w;
  }
  if (w.count >= rateLimitPerMinute) {
    const retryAfterSec = Math.max(1, Math.ceil((windowStart + 60000 - now) / 1000));
    return { allowed: false, retryAfterSec };
  }
  w.count += 1;
  return { allowed: true };
}

/**
 * Check daily/monthly USD quota for a key against usageDaily aggregates.
 * @returns {Promise<{ allowed: boolean, reason?: string }>}
 */
export async function checkQuota(apiKeyRecord) {
  if (!apiKeyRecord) return { allowed: true };
  const { dailyQuotaUsd, monthlyQuotaUsd, key } = apiKeyRecord;
  if (!dailyQuotaUsd && !monthlyQuotaUsd) return { allowed: true };

  const { getApiKeyCostSince } = await import("./usageRepo.js");

  if (dailyQuotaUsd) {
    const startOfDay = new Date();
    startOfDay.setHours(0, 0, 0, 0);
    const spent = await getApiKeyCostSince(key, startOfDay.toISOString());
    if (spent >= dailyQuotaUsd) return { allowed: false, reason: `Daily quota exceeded ($${spent.toFixed(4)} / $${dailyQuotaUsd})` };
  }
  if (monthlyQuotaUsd) {
    const startOfMonth = new Date();
    startOfMonth.setDate(1);
    startOfMonth.setHours(0, 0, 0, 0);
    const spent = await getApiKeyCostSince(key, startOfMonth.toISOString());
    if (spent >= monthlyQuotaUsd) return { allowed: false, reason: `Monthly quota exceeded ($${spent.toFixed(4)} / $${monthlyQuotaUsd})` };
  }
  return { allowed: true };
}
