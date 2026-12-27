export type Person = { id: string; display_name: string };

export type IncidentActivity = {
  id: string;
  kind: "note" | "assigned";
  actor?: Person;
  assignee?: Person;
  body?: string;
  created_at: string;
};
