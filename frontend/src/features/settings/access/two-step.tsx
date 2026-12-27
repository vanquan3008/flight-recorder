import { useMutation } from "@tanstack/react-query";
import { ShieldCheck } from "lucide-react";
import { type FormEvent, useState } from "react";
import { api } from "../../../shared/api";
import { useAuth } from "../../../shared/session";
import { Badge, CopyButton, Panel } from "../../../shared/ui";
import { dangerButtonClass, primaryButtonClass, secondaryButtonClass } from "../../../shared/ui/styles";
import { FormError } from "../form-parts";

const fieldClass = "w-full rounded-lg border border-glass-field-edge bg-glass-field px-3 py-2 text-[13px] text-text";
const labelClass = "grid gap-1.5 text-[11.5px] font-semibold text-muted";
/** A password is sent exactly as typed: spaces at its ends are part of it. */
const field = (event: FormEvent<HTMLFormElement>, name: string) => String(new FormData(event.currentTarget).get(name) || "");
/** Apps show codes as "123 456", and people paste them that way. */
const codeOf = (event: FormEvent<HTMLFormElement>) => field(event, "code").replace(/\s/g, "");
// Passwords, the setup key and the recovery codes leave memory with the form instead of lingering in the cache.
const forget = { gcTime: 0 };

/** Two-step sign-in for the signed-in account: a code from an authenticator app after the password. */
export function TwoStepSection({ onStored }: { onStored?: () => void }) {
  const { credential, session } = useAuth();
  const enabled = Boolean(session?.user.mfa_enabled);
  const [setup, setSetup] = useState<{ secret: string; otpauth_url: string } | null>(null);
  const [recovery, setRecovery] = useState<string[] | null>(null);
  const post = <T,>(path: string, body: object) => api<T>(`/api/v1/auth/mfa/${path}`, credential, { method: "POST", body: JSON.stringify(body) });
  const begin = useMutation({ ...forget, mutationFn: (password: string) => post<{ secret: string; otpauth_url: string }>("setup", { password }), onSuccess: (result) => { setSetup(result); begin.reset(); } });
  const enable = useMutation({
    ...forget,
    mutationFn: (code: string) => post<{ recovery_codes: string[] }>("enable", { code }),
    // The session reloads at once, so every screen knows two-step sign-in is on even if this one is left early.
    onSuccess: (result) => { setSetup(null); setRecovery(result.recovery_codes); enable.reset(); void session?.refresh(); },
  });
  const disable = useMutation({ ...forget, mutationFn: (body: { password: string; code: string }) => post<void>("disable", body), onSuccess: () => { disable.reset(); return session?.refresh(); } });
  const stored = () => { setRecovery(null); onStored?.(); };

  return <Panel title="Two-step sign-in" meta={<Badge value={enabled || recovery ? "ACTIVE" : "OFF"} />}>
    <div className="grid max-w-xl gap-3.5 p-5 text-[13px] leading-relaxed">
      <p className="m-0 flex items-start gap-2.5 text-muted"><ShieldCheck size={16} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
        After your password, sign-in asks for a 6-digit code from an authenticator app on your phone. A stolen password alone then opens nothing.</p>
      {recovery ? <section aria-label="Recovery codes" className="grid gap-2.5 rounded-xl border border-warning/55 bg-warning/10 p-4">
        <strong className="text-text">Two-step sign-in is on. Store these recovery codes now.</strong>
        <span className="text-muted">Each works once in place of a code, for when you lose your phone. They are not shown again.</span>
        <code className="grid grid-cols-2 gap-x-6 gap-y-1 font-mono text-[13px] text-text max-[520px]:grid-cols-1">{recovery.map((code) => <span key={code}>{code}</span>)}</code>
        <span className="flex flex-wrap items-center gap-2"><CopyButton value={recovery.join("\n")} label="Copy recovery codes" /><button type="button" className={primaryButtonClass} onClick={stored}>I have stored them</button></span>
      </section> : enabled ? <form className="grid gap-3" onSubmit={(event) => { event.preventDefault(); disable.mutate({ password: field(event, "password"), code: codeOf(event) }); }}>
        <label className={labelClass}>Password<input className={fieldClass} type="password" name="password" required autoComplete="current-password" /></label>
        <label className={labelClass}>Current code, or a recovery code<input className={fieldClass} name="code" required autoComplete="one-time-code" /></label>
        <span><button type="submit" className={dangerButtonClass} disabled={disable.isPending}>{disable.isPending ? "Turning off…" : "Turn off two-step sign-in"}</button></span>
        <FormError error={disable.error} />
      </form> : setup ? <form className="grid gap-3" onSubmit={(event) => { event.preventDefault(); enable.mutate(codeOf(event)); }}>
        <span>1. In your authenticator app, add an account and enter this key (or <a className="text-accent underline" href={setup.otpauth_url}>open the app on this device</a>). The key works for 15 minutes.</span>
        <span className="flex flex-wrap items-center gap-2"><code className="break-all rounded-lg bg-surface-sunken px-3 py-2 font-mono text-[13px] tracking-wider text-text">{setup.secret.match(/.{1,4}/g)?.join(" ")}</code><CopyButton value={setup.secret} label="Copy setup key" /></span>
        <label className={labelClass}>2. Enter the 6-digit code the app shows<input className={`${fieldClass} max-w-40 font-mono tracking-widest`} name="code" required inputMode="numeric" pattern="[0-9 ]{6,9}" maxLength={9} autoComplete="one-time-code" /></label>
        <span className="flex flex-wrap gap-2"><button type="submit" className={primaryButtonClass} disabled={enable.isPending}>{enable.isPending ? "Checking…" : "Turn on"}</button>
          <button type="button" className={secondaryButtonClass} onClick={() => { setSetup(null); enable.reset(); }}>Cancel</button></span>
        <FormError error={enable.error} />
      </form> : <form className="grid gap-3" onSubmit={(event) => { event.preventDefault(); begin.mutate(field(event, "password")); }}>
        <label className={labelClass}>Confirm your password to start<input className={fieldClass} type="password" name="password" required autoComplete="current-password" /></label>
        <span><button type="submit" className={primaryButtonClass} disabled={begin.isPending}>{begin.isPending ? "Starting…" : "Set up two-step sign-in"}</button></span>
        <FormError error={begin.error} />
      </form>}
    </div>
  </Panel>;
}
