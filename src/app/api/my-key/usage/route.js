import { NextResponse } from "next/server";
import { getApiKeyByValue, getApiKeySelfServiceSummary } from "@/lib/localDb";

export const dynamic = "force-dynamic";

// POST /api/my-key/usage — self-service lookup. Public route (see dashboardGuard.js
// PUBLIC_API_PATHS): the API key value itself is the credential, no dashboard login.
export async function POST(request) {
  try {
    const { key } = await request.json();
    if (!key || typeof key !== "string") {
      return NextResponse.json({ error: "API key is required" }, { status: 400 });
    }

    const record = await getApiKeyByValue(key);
    if (!record) {
      return NextResponse.json({ error: "Invalid API key" }, { status: 404 });
    }

    const summary = await getApiKeySelfServiceSummary(key);

    return NextResponse.json({
      name: record.name,
      isActive: record.isActive,
      groupName: record.groupName,
      rateLimitPerMinute: record.rateLimitPerMinute,
      dailyQuotaUsd: record.dailyQuotaUsd,
      monthlyQuotaUsd: record.monthlyQuotaUsd,
      allowedProviders: record.allowedProviders,
      ...summary,
    });
  } catch (error) {
    console.log("Error fetching key usage:", error);
    return NextResponse.json({ error: "Failed to fetch key usage" }, { status: 500 });
  }
}
