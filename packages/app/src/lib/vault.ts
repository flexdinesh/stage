import { ApiError } from "../api/client.ts";
import type { Task, VaultList } from "../api/types.ts";
import { canInteractLive } from "./liveAccess.ts";
import { reviewIdPattern } from "./taskSession.ts";

export const vaultName = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

export function privateRun(task: Task, teams: boolean) {
  return task.runBy === "stage" && task.agentRun === null && task.session !== null &&
    task.launchAttempt > 0 && task.connectionActive && !task.pause && !task.archivedAt && !task.closedAt &&
    !task.completedAt && task.scheduleId === null && (task.state === "running" || task.state === "needs_input") &&
    canInteractLive(task, teams);
}

type Scope = {
  taskId: number;
  attempt: number;
  projectId: number;
  machineId: number;
  accountId: number | undefined;
  teamId: number | undefined;
  target?: string;
};

export function matchesVault(list: VaultList, scope: Scope) {
  if (!list || list.taskId !== scope.taskId || list.attempt !== scope.attempt ||
    list.projectId !== scope.projectId || list.machineId !== scope.machineId ||
    ![list.teamId, list.accountId, list.machineId, list.projectId, list.taskId, list.attempt]
      .every((id) => Number.isSafeInteger(id) && id > 0) ||
    (scope.accountId !== undefined && list.accountId !== scope.accountId) ||
    (scope.teamId !== undefined && list.teamId !== scope.teamId) ||
    (scope.target !== undefined && list.target !== scope.target) ||
    typeof list.target !== "string" || !vaultName.test(list.target) ||
    typeof list.revision !== "string" || !list.revision ||
    !list.lastUsedAt || typeof list.lastUsedAt !== "object" || Array.isArray(list.lastUsedAt) ||
    !Array.isArray(list.entries) || list.entries.length > 128) return false;
  const ids = new Set<string>();
  const names = new Set<string>();
  for (const entry of list.entries) {
    if (!entry || typeof entry.name !== "string" || !vaultName.test(entry.name) ||
      typeof entry.id !== "string" || !reviewIdPattern.test(entry.id) || entry.id === "00000000-0000-0000-0000-000000000000" ||
      !Number.isSafeInteger(entry.version) || entry.version <= 0 ||
      ids.has(entry.id) || names.has(entry.name)) return false;
    names.add(entry.name);
    ids.add(entry.id);
  }
  return Object.entries(list.lastUsedAt).every(([id, time]) =>
    ids.has(id) && typeof time === "string" && Number.isFinite(Date.parse(time)));
}

export const changed = "The vault or run changed. Refresh and review the current version.";

export function vaultFailure(error: unknown, writing = false) {
  if (error instanceof ApiError) {
    if (error.code === "secret_vault_locked") return "Vault locked. Ask the operator to check the key and catalog before restarting Stage.";
    if (error.code === "secret_unavailable") return "Vault unavailable for this run. Check that saved input is enabled for this project and machine.";
    if (error.status === 401 || error.status === 403) return "Vault locked. Open Stage as the run owner on a trusted connection.";
    if (error.status === 409 || error.status === 404) return changed;
    if (error.status === 400) return "Stage rejected the change. Check the name and value.";
  }
  return writing ? "The change may have been saved. Refresh before taking further action." : "Couldn’t load the vault. Refresh to try again.";
}
