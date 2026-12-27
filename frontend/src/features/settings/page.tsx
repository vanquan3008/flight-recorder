import { useSearchParams } from "react-router-dom";
import { useAuth } from "../../shared/session";
import { canManageRole } from "../../shared/session";
import { ActivePill, PageHeader } from "../../shared/ui";
import { AccountsSection } from "./access/accounts";
import { AuditSection, PlatformAuditSection } from "./access/audit";
import { IngestTokensSection } from "./integrations/ingest-tokens";
import { MembersSection } from "./access/members";
import { ProjectsSection } from "./projects/projects";
import { WebhooksSection } from "./integrations/webhooks";
import { TwoStepSection } from "./access/two-step";

const sections = {
  projects: ["Projects", ProjectsSection],
  security: ["Security", TwoStepSection],
  tokens: ["Ingest tokens", IngestTokensSection],
  webhooks: ["Webhooks", WebhooksSection],
  members: ["Members", MembersSection],
  audit: ["Audit", AuditSection],
  accounts: ["Accounts", AccountsSection],
  "platform-audit": ["Platform audit", PlatformAuditSection],
} as const;

type Section = keyof typeof sections;

/** What a person can use: everyone sees projects and their own sign-in security; owners also run their project; super administrators manage accounts and read their audit trail. */
function availableSections(session: ReturnType<typeof useAuth>["session"]): Section[] {
  if (!session) return ["projects"];
  return [
    "projects",
    "security",
    ...(canManageRole(session.role) ? ["tokens", "webhooks", "members", "audit"] as const : []),
    ...(session.user.platform_admin ? ["accounts", "platform-audit"] as const : []),
  ];
}

export function SettingsPage() {
  const { session } = useAuth();
  const [params, setParams] = useSearchParams();
  const available = availableSections(session);
  const requested = params.get("tab");
  const tab = available.find((value) => value === requested) ?? available[0];
  const Content = sections[tab][1];
  return <>
    <PageHeader title="Settings">Projects, people and access. What you can change depends on your role in the project.</PageHeader>
    <div className="segmented tabs relative mb-4 flex min-w-0 max-w-full flex-wrap self-start gap-1 rounded-xl border border-glass-divider bg-surface/35 p-1 max-md:flex-nowrap max-md:self-stretch max-md:overflow-x-auto max-md:[scrollbar-width:none]">
      <ActivePill watch={tab} selector="[aria-pressed=true]" className="rounded-lg bg-btn shadow-sm" />
      {available.map((value) => (
        <button
          type="button"
          className="chip relative shrink-0 rounded-lg px-4.5 py-1.5 text-[12.5px] max-md:py-2 font-semibold text-muted transition-colors hover:text-text aria-pressed:text-btn-text"
          aria-pressed={tab === value}
          key={value}
          onClick={() => {
            const next = new URLSearchParams(params);
            next.set("tab", value);
            setParams(next);
          }}
        >
          {sections[value][0]}
        </button>
      ))}
    </div>
    <Content />
  </>;
}
