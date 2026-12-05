import { HttpStatusBadge, MethodBadge, logBodyText, normalizeSeverityText, parseHttpLog } from "../../shared/ui";

export function normalizeSeverity(severity?: string): string {
  return severity ? normalizeSeverityText(severity) : "—";
}

export function FormattedLogLine({ body }: { body: unknown }) {
  const text = logBodyText(body);
  const parsed = parseHttpLog(text);

  if (!parsed) {
    return (
      <code className="log-line-code inline-flex min-w-0 max-w-full items-center gap-2 overflow-hidden font-mono text-[11.5px] leading-snug whitespace-nowrap" title={text}>
        <span className="log-raw truncate text-text">{text}</span>
      </code>
    );
  }

  return (
    <code className="log-line-code inline-flex min-w-0 max-w-full items-center gap-2 overflow-hidden font-mono text-[11.5px] leading-snug whitespace-nowrap" title={text}>
      <MethodBadge method={parsed.method} />
      <span className="log-path min-w-0 flex-1 truncate font-semibold text-text font-mono" title={parsed.path}>
        {parsed.path}
      </span>
      <HttpStatusBadge status={parsed.status} />
      <span className="log-duration shrink-0 text-[11px] text-muted font-mono">
        {parsed.duration}
      </span>
      {parsed.restText && (
        <span className="log-extra truncate text-[11px] text-faint opacity-70" title={parsed.restText}>
          {parsed.restText}
        </span>
      )}
    </code>
  );
}
