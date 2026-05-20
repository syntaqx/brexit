// Operator role gating for the Sudo console. Mirrors the seeded
// operators in scripts/seed/fixtures.go.
//
//   admin   - full access. Impersonation, adapter switching, operator mgmt.
//   ops     - money-movement queues. Applications / fraud / disputes /
//             adapters. No CRM editing surfaces.
//   crm     - relationship surfaces. Customers / contacts / pipeline /
//             cases / activities. No fraud / adapter / impersonation.
//   viewer  - read-only everywhere.
//
// Backend handlers are individually role-gated via
// internal/api/tenancy_helpers.go requireOperator(). This module is
// purely about hiding nav surfaces a role can't usefully visit.

export type OperatorRole = "admin" | "ops" | "crm" | "viewer";

export const ROLE_LABELS: Record<string, string> = {
  admin: "admin",
  ops: "ops",
  crm: "crm",
  viewer: "viewer",
};

export interface NavItem {
  href: string;
  label: string;
  badge?:
    | "pending_applications"
    | "pending_approvals"
    | "untriaged_declines"
    | "open_cases"
    | "unread_notifications";
  // Roles that can see this nav entry. `admin` always sees everything;
  // it is implicit and need not be listed.
  roles: OperatorRole[];
}

export interface NavGroup {
  label: string;
  items: NavItem[];
}

const ALL_NAV: NavGroup[] = [
  {
    label: "ops",
    items: [
      { href: "/", label: "ops home", roles: ["ops", "crm", "viewer"] },
      {
        href: "/applications",
        label: "applications",
        badge: "pending_applications",
        roles: ["ops", "viewer"],
      },
      {
        href: "/fraud",
        label: "fraud",
        badge: "untriaged_declines",
        roles: ["ops", "viewer"],
      },
      {
        href: "/cases",
        label: "cases",
        badge: "open_cases",
        roles: ["ops", "crm", "viewer"],
      },
    ],
  },
  {
    label: "crm",
    items: [
      { href: "/customers", label: "customers", roles: ["ops", "crm", "viewer"] },
      { href: "/crm/pipeline", label: "pipeline", roles: ["crm", "viewer"] },
    ],
  },
  {
    label: "system",
    items: [
      {
        href: "/notifications",
        label: "inbox",
        badge: "unread_notifications",
        roles: ["ops", "crm", "viewer"],
      },
    ],
  },
];

export function visibleNav(roles: OperatorRole[]): NavGroup[] {
  const isAdmin = roles.includes("admin");
  if (isAdmin) return ALL_NAV;
  // Viewer-equivalent fallback if no role is set: show read-only nav.
  const effective = roles.length ? roles : (["viewer"] as OperatorRole[]);
  return ALL_NAV.map((g) => ({
    ...g,
    items: g.items.filter((i) => i.roles.some((r) => effective.includes(r))),
  })).filter((g) => g.items.length > 0);
}

export function canMutate(roles: string[]): boolean {
  // Anyone except a pure viewer can mutate, gated further per-endpoint
  // by the backend.
  return roles.some((r) => r !== "viewer");
}

export function hasRole(roles: string[], target: OperatorRole): boolean {
  return roles.includes("admin") || roles.includes(target);
}
