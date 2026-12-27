import { useMutation } from "@tanstack/react-query";
import { ArrowRight, Eye, EyeOff, LoaderCircle, Lock, Mail, ShieldCheck } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { APIError, api, setAccessToken } from "../../shared/api";
import type { SessionView } from "../../shared/session";
import { FormAlert, FormField } from "../../shared/ui";
import { useAuth } from "../../shared/session";
import { WelcomeSignal } from "./welcome-signal";

export function Welcome() {
  const { signIn } = useAuth();
  const [showPassword, setShowPassword] = useState(false);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  // The server asks for the second step only after the password was right.
  const [needsCode, setNeedsCode] = useState(false);

  const request = useMutation({
    gcTime: 0, // the password does not outlive the form
    mutationFn: (body: { email: string; password: string; code?: string }) =>
      api<SessionView>("/api/v1/auth/login", "", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: (view: SessionView) => {
      if (view.access_token) setAccessToken(view.access_token);
      signIn?.(view);
    },
    onError: (error) => { if (error instanceof APIError && error.code === "MFA_REQUIRED") setNeedsCode(true); },
  });
  const asksForCode = request.error instanceof APIError && request.error.code === "MFA_REQUIRED";
  // The code field appears below the fields already filled in; move there so the next keystroke lands in it.
  useEffect(() => { if (needsCode) document.getElementById("code")?.focus(); }, [needsCode]);

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    request.mutate({
      email: (email || String(values.get("email") || "")).trim(),
      password: password || String(values.get("password") || ""),
      ...(needsCode ? { code: String(values.get("code") || "").replace(/\s/g, "") } : {}),
    });
  };

  return (
    <section className="flex min-h-0 flex-1 w-full overflow-y-auto p-4 sm:p-6">
      <div className="m-auto grid w-full max-w-[440px] overflow-hidden rounded-2xl border border-line bg-surface-solid shadow-[0_18px_60px_rgba(15,35,75,0.09)] motion-safe:animate-appear min-[860px]:max-w-[960px] min-[860px]:grid-cols-[1.08fr_1fr]">
        <WelcomeSignal />
        <div className="my-auto min-w-0 px-6 py-9 sm:p-10 lg:p-12">
          <h1 className="text-2xl font-bold tracking-tight text-text">
            Welcome to TracePilot
          </h1>
          <p className="mt-2 mb-6 text-sm leading-relaxed text-muted">
            Sign in with your workspace account.
          </p>
          {/* Form */}
          <form className="grid gap-3.5" onSubmit={submit}>
            <FormField
              id="email"
              name="email"
              type="email"
              label="Email"
              icon={Mail}
              required
              autoComplete="username"
              maxLength={254}
              placeholder="you@company.com"
              value={email}
              onChange={(e) => { setEmail(e.target.value); setNeedsCode(false); }}
            />

            <FormField
              id="password"
              name="password"
              type={showPassword ? "text" : "password"}
              label="Password"
              icon={Lock}
              required
              maxLength={1024}
              autoComplete="current-password"
              placeholder="••••••••••••"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              rightElement={
                <button
                  type="button"
                  onClick={() => setShowPassword(!showPassword)}
                  aria-pressed={showPassword}
                  className="rounded text-muted transition-colors hover:text-text"
                  aria-label={showPassword ? "Hide password" : "Show password"}
                >
                  {showPassword ? <EyeOff size={16} /> : <Eye size={16} />}
                </button>
              }
            />

            {needsCode && <p role="status" className="sr-only">Password accepted. Enter the code from your authenticator app.</p>}
            {needsCode && (
              <FormField
                id="code"
                name="code"
                label="Code from your authenticator app"
                icon={ShieldCheck}
                required
                maxLength={32}
                autoComplete="one-time-code"
                placeholder="123456"
                hint="Lost your phone? Enter one of your recovery codes instead."
              />
            )}

            <FormAlert message={asksForCode ? undefined : request.error?.message} />

            {/* Submit CTA Button */}
            <button
              type="submit"
              disabled={request.isPending}
              className="group relative mt-2 flex w-full items-center justify-center gap-2 overflow-hidden rounded-xl border border-btn-border bg-btn py-2.75 px-4 text-xs sm:text-sm font-semibold text-white shadow-sm transition-colors hover:bg-btn-hover disabled:cursor-progress disabled:opacity-80"
            >
              <span aria-hidden="true" className="pointer-events-none absolute inset-0 -translate-x-[120%] -skew-x-12 bg-linear-to-r from-transparent via-white/20 to-transparent transition-transform duration-700 group-hover:translate-x-[120%]" />
              {request.isPending ? (
                <>
                  <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
                  <span>Signing in…</span>
                </>
              ) : (
                <>
                  <span>Sign in</span>
                  <ArrowRight className="size-4 transition-transform duration-150 group-hover:translate-x-0.5" aria-hidden="true" />
                </>
              )}
            </button>
          </form>

          <p className="mt-6 text-xs leading-relaxed text-muted">
            Need access? Ask your administrator to create an account or reset your password.
          </p>
        </div>
      </div>
    </section>
  );
}
