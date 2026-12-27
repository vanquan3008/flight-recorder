import { apiResponse } from "./client";

/** The most rows the API puts in one export. */
export const maxExportRows = 50_000;

const newline = 10;
const quote = 34;

/** Counts records as the bytes pass: every line of NDJSON, or in CSV the line ends outside quotes, less the header. */
function rowCounter(csv: boolean) {
  let rows = csv ? -1 : 0;
  let quoted = false;
  return {
    add(bytes: Uint8Array) {
      for (const byte of bytes) {
        if (csv && byte === quote) quoted = !quoted;
        else if (byte === newline && !quoted) rows++;
      }
    },
    rows: () => Math.max(0, rows),
  };
}

export function countRows(bytes: Uint8Array, csv: boolean): number {
  const counter = rowCounter(csv);
  counter.add(bytes);
  return counter.rows();
}

/** Saves an export as a file and returns its number of rows. A download that breaks off throws, so part of the data is never saved. */
export async function downloadExport(path: string, credential: string, name: string, format: "csv" | "ndjson", signal?: AbortSignal): Promise<number> {
  const target = new URL(path, window.location.origin);
  // Set, not appended: the filters of a list carry its page size.
  target.searchParams.set("limit", String(maxExportRows));
  target.searchParams.set("format", format);
  const response = await apiResponse(`${target.pathname}${target.search}`, credential, { signal });
  // The file is held once, as a blob, and counted chunk by chunk: an export can be hundreds of megabytes.
  const blob = await response.blob();
  const counter = rowCounter(format === "csv");
  if (typeof blob.stream === "function") {
    const reader = blob.stream().getReader();
    for (let chunk = await reader.read(); !chunk.done; chunk = await reader.read()) counter.add(chunk.value);
  } else counter.add(new Uint8Array(await blob.arrayBuffer()));
  signal?.throwIfAborted();
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `${name}-${new Date().toISOString().slice(0, 19).replaceAll(":", "")}.${format}`;
  link.click();
  // The browser reads the URL after this handler returns.
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
  return counter.rows();
}
