import { Plus } from "lucide-react";
import { useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { canManageRole, useAuth } from "../../shared/session";
import { ErrorState, FormAlert, Loading, PageHeader, Panel, formatCount } from "../../shared/ui";
import { contextURL } from "../../shared/ui/links";
import { primaryButtonClass } from "../../shared/ui/styles";
import { type AlertDefinition, type AlertRule, ruleStatus } from "./model";
import { RuleForm } from "./rule-form";
import { RuleItem } from "./rule-item";
import { useAlertActions, useAlertRules } from "./use-alerts";

const order = { firing: 0, pending: 1, waiting: 2, ok: 3, snoozed: 4, off: 5 };

export function AlertsPage() {
  const { session } = useAuth();
  const { search } = useLocation();
  const editable = canManageRole(session?.role);
  const query = useAlertRules();
  const { save, toggle, snooze, remove } = useAlertActions();
  const [editing, setEditing] = useState<AlertRule | "new" | null>(null);
  const top = useRef<HTMLDivElement>(null);

  if (query.isError && !query.data) return <ErrorState error={query.error} retry={() => void query.refetch()} fullPage />;
  const rules = [...(query.data?.data ?? [])].sort((a, b) => order[ruleStatus(a)] - order[ruleStatus(b)] || a.name.localeCompare(b.name));
  const firing = rules.filter((rule) => ruleStatus(rule) === "firing").length;
  const failure = toggle.error || snooze.error || remove.error;
  const open = (next: AlertRule | "new") => {
    save.reset();
    setEditing(next);
    top.current?.scrollIntoView?.({ block: "start" });
  };
  const submit = (definition: AlertDefinition) =>
    save.mutate({ id: editing && editing !== "new" ? editing.id : undefined, definition }, { onSuccess: () => setEditing(null) });
  const newRule = <button type="button" className={`${primaryButtonClass} shrink-0`} onClick={() => open("new")}><Plus size={14} aria-hidden="true" />New rule</button>;

  return (
    <div ref={top} className="min-w-0">
      <PageHeader title="Alerts" action={editable && !editing && rules.length > 0 ? newRule : undefined}>
        Rules run every minute. A firing rule opens an incident, and an open incident resolves itself once the service recovers.{" "}
        {editable && <Link className="font-semibold text-accent hover:underline" to={contextURL("/settings?tab=webhooks", search)}>Send to a webhook</Link>}
      </PageHeader>
      {editing && (
        <Panel title={editing === "new" ? "New rule" : `Edit ${editing.name}`} className="motion-safe:animate-appear">
          <RuleForm key={editing === "new" ? "new" : editing.id} initial={editing === "new" ? undefined : editing} pending={save.isPending} error={save.error} onSave={submit} onCancel={() => setEditing(null)} />
        </Panel>
      )}
      <Panel title="Rules" meta={query.isPending ? undefined : `${formatCount(rules.length, "rule")}${firing ? ` · ${firing} firing` : ""}`}>
        {failure && <div className="p-4 pb-0"><FormAlert message={failure.message} /></div>}
        {query.isPending ? <Loading /> : rules.length ? (
          <ul className="m-0 list-none p-0">
            {rules.map((rule) => (
              <RuleItem key={rule.id} rule={rule} editable={editable} busy={toggle.isPending || snooze.isPending || remove.isPending}
                onEdit={() => open(rule)} onToggle={() => toggle.mutate(rule)} onSnooze={(minutes) => snooze.mutate({ rule, minutes })}
                onDelete={() => remove.mutate(rule, { onSuccess: () => setEditing((current) => current !== "new" && current?.id === rule.id ? null : current) })} />
            ))}
          </ul>
        ) : (
          <div className="grid justify-items-center gap-3 px-6 py-12 text-center">
            <p className="m-0 max-w-md text-sm text-muted">
              No rules yet. TracePilot already opens incidents when a service moves away from its usual behaviour; a rule adds a limit you choose, such as errors above 5%.
            </p>
            {editable ? !editing && newRule : <p className="m-0 text-xs text-faint">A project owner can add rules.</p>}
          </div>
        )}
      </Panel>
    </div>
  );
}
