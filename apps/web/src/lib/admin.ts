import { apiBase } from "./api";

export interface AdminUsage {
  periodStart: string;
  egressGB: number;
  freeGB: number;
  lockGB: number;
  warnPercent: number;
  locked: boolean;
  override: boolean;
  projectedGB: number;
}

export interface AdminSettings {
  lockGB: number;
  warnPercent: number;
  qualityCap: "720p" | "360p";
  defaultMaxMembers: number;
}

export interface AdminMember {
  id: string;
  nickname: string;
  ip: string;
  isOwner: boolean;
  streaming: boolean;
}

export interface AdminRoom {
  code: string;
  name: string;
  members: AdminMember[];
  streams: number;
}

export interface AdminOverview {
  usage: AdminUsage;
  settings: AdminSettings;
  rooms: AdminRoom[];
}

export interface AdminBan {
  id: string;
  deviceId?: string;
  ip?: string;
  blockIp: boolean;
  reason: string;
  nickname?: string;
  createdAt: string;
}

export class AdminError extends Error {
  constructor(public status: number) {
    super(`admin: HTTP ${status}`);
  }
}

const KEY = "telinha.adminSecret";
export const getSecret = () => sessionStorage.getItem(KEY);
export const setSecret = (s: string) => sessionStorage.setItem(KEY, s);
export const clearSecret = () => sessionStorage.removeItem(KEY);

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(apiBase() + "/api/admin" + path, {
    method,
    headers: { Authorization: `Bearer ${getSecret() ?? ""}`, ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) throw new AdminError(res.status);
  if (res.status === 204 || res.status === 201) return undefined as T;
  return (await res.json()) as T;
}

export const adminApi = {
  overview: () => call<AdminOverview>("GET", "/overview"),
  saveSettings: (s: AdminSettings) => call<AdminSettings>("PUT", "/settings", s),
  lock: () => call<void>("POST", "/budget/lock"),
  unlock: () => call<void>("POST", "/budget/unlock"),
  deleteRoom: (code: string) => call<void>("DELETE", `/rooms/${encodeURIComponent(code)}`),
  bans: () => call<AdminBan[]>("GET", "/bans"),
  ban: (b: { deviceId?: string; ip?: string; blockIp: boolean; reason: string }) => call<void>("POST", "/bans", b),
  unban: (id: string) => call<void>("DELETE", `/bans/${encodeURIComponent(id)}`),
};

/** "123,4" — formato brasileiro com uma casa decimal. */
export const gb = (n: number) => n.toLocaleString("pt-BR", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
