const pad = (n: number) => String(n).padStart(2, "0");

export const formatAxisTick = (isoString?: string, durationMs = 0) => {
  if (!isoString) return "";
  const t = Date.parse(isoString);
  if (Number.isNaN(t)) return "";
  const d = new Date(t);
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (durationMs > 24 * 3600_000) return `${pad(d.getDate())}/${pad(d.getMonth() + 1)} ${time}`;
  return time;
};

export const formatTooltipTime = (fromIso?: string, toIso?: string) => {
  if (!fromIso) return "";
  const d1 = new Date(fromIso);
  if (Number.isNaN(d1.getTime())) return "";
  const y = d1.getFullYear();
  const m = pad(d1.getMonth() + 1);
  const d = pad(d1.getDate());
  const t1 = `${pad(d1.getHours())}:${pad(d1.getMinutes())}`;
  if (!toIso) return `${y}-${m}-${d} ${t1}`;
  const d2 = new Date(toIso);
  if (Number.isNaN(d2.getTime())) return `${y}-${m}-${d} ${t1}`;
  const t2 = `${pad(d2.getHours())}:${pad(d2.getMinutes())}`;
  const sameDay = d1.getFullYear() === d2.getFullYear() && d1.getMonth() === d2.getMonth() && d1.getDate() === d2.getDate();
  if (sameDay) return `${y}-${m}-${d} ${t1} — ${t2}`;
  return `${m}/${d} ${t1} — ${pad(d2.getMonth() + 1)}/${pad(d2.getDate())} ${t2}`;
};

export const formatDateRange = (from?: string, to?: string) => {
  if (!from || !to) return "";
  const d1 = new Date(from);
  const d2 = new Date(to);
  if (Number.isNaN(d1.getTime()) || Number.isNaN(d2.getTime())) return "";
  const f1 = `${d1.getFullYear()}-${pad(d1.getMonth() + 1)}-${pad(d1.getDate())}`;
  const f2 = `${d2.getFullYear()}-${pad(d2.getMonth() + 1)}-${pad(d2.getDate())}`;
  return f1 === f2 ? f1 : `${f1} — ${f2}`;
};

