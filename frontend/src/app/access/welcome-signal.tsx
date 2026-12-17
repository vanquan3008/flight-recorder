import { Activity } from "lucide-react";

/** A static example waterfall, independent of the signed-in project's telemetry. */
export function WelcomeSignal() {
  const spans = [
    ["api-gateway", 0, 100, "bg-sky-400"],
    ["checkout", 7, 84, "bg-blue-400"],
    ["inventory", 15, 21, "bg-teal-400"],
    ["payments", 37, 49, "bg-amber-400"],
    ["postgres", 43, 32, "bg-violet-400"],
  ] as const;

  return (
    <div className="relative hidden flex-col justify-between gap-10 overflow-hidden bg-linear-to-br from-[#102959] via-[#10214a] to-[#08142e] p-10 text-white min-[860px]:flex lg:p-12">
      <div className="absolute inset-0 bg-[radial-gradient(#98bfff26_1px,transparent_1px)] [background-size:18px_18px]" aria-hidden="true" />
      <div className="relative">
        <div className="mb-6 flex items-center gap-2 text-xs font-semibold uppercase tracking-widest text-sky-200">
          <Activity size={18} /> OpenTelemetry
        </div>
        <h2 className="text-[32px] leading-tight font-bold tracking-tight">Follow a request across services.</h2>
        <p className="mt-3 text-sm leading-relaxed text-blue-100">Inspect spans, find the logs behind an error and track the incident in one place.</p>
      </div>
      <div className="relative rounded-xl border border-blue-200/15 bg-[#0c1937] p-5 shadow-xl" aria-hidden="true">
        <div className="mb-4 flex items-center justify-between text-xs">
          <strong>POST /checkout</strong><span className="text-sky-200">Example trace</span>
        </div>
        <div className="grid grid-cols-[auto_1fr] items-center gap-x-5 gap-y-3">
          {spans.map(([service, start, width, color]) => (
            <div className="contents" key={service}>
              <span className="font-mono text-[11px] text-blue-100">{service}</span>
              <div className="h-2 rounded-sm bg-white/5">
                <div className={"h-full rounded-sm " + color} style={{ marginLeft: start + "%", width: width + "%" }} />
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
