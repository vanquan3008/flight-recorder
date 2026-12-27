export type AttributeFilter = { key: string; value: string; exclude: boolean };
export const maxAttributeFilters = 10;

/** Reads key=value or key!=value. The first equals sign separates them, as the API does. */
export function parseAttributeFilter(text: string): AttributeFilter | null {
  const at = text.indexOf("=");
  if (at < 1 || at === text.length - 1) return null;
  const exclude = text[at - 1] === "!";
  const key = text.slice(0, exclude ? at - 1 : at).trim();
  return key ? { key, value: text.slice(at + 1), exclude } : null;
}

/** Writes a filter back as text, or null when the API could not read it back as the same filter. */
export function formatAttributeFilter({ key, value, exclude }: AttributeFilter): string | null {
  const text = `${key}${exclude ? "!=" : "="}${value}`;
  const parsed = parseAttributeFilter(text);
  return text.length <= 1000 && parsed?.key === key && parsed.value === value && parsed.exclude === exclude ? text : null;
}

/** The text an attribute is stored, shown and filtered as. */
export const attributeText = (value: unknown): string => value !== null && typeof value === "object" ? JSON.stringify(value) : String(value ?? "");

/** Adds a filter, replacing the opposite one for the same value. */
export function withAttributeFilter(params: URLSearchParams, text: string): URLSearchParams {
  const added = parseAttributeFilter(text);
  const next = new URLSearchParams(params);
  if (!added) return next;
  const opposite = formatAttributeFilter({ ...added, exclude: !added.exclude });
  const kept = params.getAll("attr").filter((current) => current !== text && current !== opposite);
  next.delete("attr");
  for (const filter of [...kept, text]) next.append("attr", filter);
  return next;
}

export function withoutAttributeFilter(params: URLSearchParams, text: string): URLSearchParams {
  const next = new URLSearchParams(params);
  next.delete("attr");
  for (const filter of params.getAll("attr")) if (filter !== text) next.append("attr", filter);
  return next;
}

/** Applies one filter as the API does: to the log's own and its resource's attributes. */
export function matchesAttributeFilter(attributes: unknown[], text: string): boolean {
  const filter = parseAttributeFilter(text);
  if (!filter) return false;
  const found = attributes.some((map) => map !== null && typeof map === "object" && Object.hasOwn(map, filter.key)
    && attributeText((map as Record<string, unknown>)[filter.key]) === filter.value);
  return found !== filter.exclude;
}
