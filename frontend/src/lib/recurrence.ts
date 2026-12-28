export interface RecurrenceRuleObj {
  freq: "daily" | "weekly" | "monthly" | "yearly";
  interval: number;
  weekdays?: number[];
  untilMs?: number;
}

export function parseRecurrenceRule(raw?: string): RecurrenceRuleObj | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as Partial<RecurrenceRuleObj>;
    if (
      parsed.freq === "daily" ||
      parsed.freq === "weekly" ||
      parsed.freq === "monthly" ||
      parsed.freq === "yearly"
    ) {
      return {
        freq: parsed.freq,
        interval: Math.min(365, Math.max(1, Number(parsed.interval) || 1)),
        weekdays: Array.isArray(parsed.weekdays) ? parsed.weekdays : undefined,
        untilMs: typeof parsed.untilMs === "number" ? parsed.untilMs : undefined,
      };
    }
    return null;
  } catch {
    return null;
  }
}

export function encodeRecurrenceRule(rule: RecurrenceRuleObj | null): string {
  if (!rule) return "";
  const normalized: RecurrenceRuleObj = {
    freq: rule.freq,
    interval: Math.min(365, Math.max(1, Math.round(rule.interval) || 1)),
  };
  if (rule.weekdays && rule.weekdays.length > 0) {
    normalized.weekdays = rule.weekdays;
  }
  if (typeof rule.untilMs === "number") {
    normalized.untilMs = rule.untilMs;
  }
  return JSON.stringify(normalized);
}

export function formatRecurrenceLabel(raw?: string): string | null {
  const r = parseRecurrenceRule(raw);
  if (!r) return null;
  const unit = { daily: "天", weekly: "周", monthly: "月", yearly: "年" }[r.freq];
  return r.interval === 1 ? `每${unit}` : `每 ${r.interval} ${unit}`;
}
