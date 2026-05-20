"use client";

// Shared context so any client component below the (authed) layout can
// ask "does the current operator hold role X" without re-fetching
// /v1/me. The layout populates this once on mount; consumers gate
// buttons / mutations against it. Backend handlers still enforce the
// same rules - this is purely about hiding affordances a viewer
// can't usefully click on.

import { createContext, useContext } from "react";

import type { OperatorRole } from "./permissions";

export interface OperatorIdentity {
  operatorID: string;
  email: string;
  roles: OperatorRole[];
}

const OperatorContext = createContext<OperatorIdentity | null>(null);

export const OperatorProvider = OperatorContext.Provider;

export function useOperator(): OperatorIdentity | null {
  return useContext(OperatorContext);
}

export function useOperatorRoles(): OperatorRole[] {
  return useContext(OperatorContext)?.roles ?? [];
}

export function useHasRole(target: OperatorRole): boolean {
  const roles = useOperatorRoles();
  return roles.includes("admin") || roles.includes(target);
}

export function useHasAnyRole(...targets: OperatorRole[]): boolean {
  const roles = useOperatorRoles();
  if (roles.includes("admin")) return true;
  return targets.some((t) => roles.includes(t));
}
