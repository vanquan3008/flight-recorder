import { useMutation } from "@tanstack/react-query";
import { Download, LoaderCircle } from "lucide-react";
import { useEffect, useRef } from "react";
import { downloadExport, maxExportRows } from "../api/download";
import { secondaryButtonClass } from "./styles";

/** Downloads everything a list matches, beyond the rows on screen, as CSV or newline-delimited JSON. */
export function ExportButtons({ path, name, credential, disabled }: { path: string; name: string; credential: string; disabled?: boolean }) {
  // Leaving the page ends the download: an export left running holds one of the server's few export slots.
  const running = useRef<AbortController | null>(null);
  useEffect(() => () => running.current?.abort(), []);
  const save = useMutation({
    mutationFn: (format: "csv" | "ndjson") => {
      running.current = new AbortController();
      return downloadExport(path, credential, name, format, running.current.signal);
    },
  });
  const count = save.data?.toLocaleString("en");
  const outcome = save.isPending ? "Preparing the export…"
    : save.isError ? `Export failed: ${save.error.message}`
    : save.data === undefined ? ""
    : save.data >= maxExportRows ? `Saved the newest ${count} rows, the limit. Narrow the filters for the rest.` : `Saved ${count} rows.`;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <span role="status" className={`text-[11.5px] empty:hidden ${save.isError ? "text-danger-fg" : "text-muted"}`}>{outcome}</span>
      {(["csv", "ndjson"] as const).map((format) => (
        <button key={format} type="button" className={secondaryButtonClass} disabled={disabled || save.isPending} onClick={() => save.mutate(format)}
          aria-label={`Export ${name} as ${format.toUpperCase()}`} title={`Up to ${maxExportRows.toLocaleString("en")} rows. The export is recorded in the audit log.`}>
          {save.isPending && save.variables === format ? <LoaderCircle size={13} className="motion-safe:animate-spin" aria-hidden="true" /> : <Download size={13} aria-hidden="true" />}
          {format === "csv" ? "CSV" : "JSON"}
        </button>
      ))}
    </span>
  );
}
