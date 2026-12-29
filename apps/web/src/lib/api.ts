import type { VersionInfo } from "@telinha/protocol";
import { getDeviceToken } from "./device";

export class ApiError extends Error {
  constructor(
    public code: string,
    public status: number,
  ) {
    super(code);
  }
}

export function apiBase(): string {
  return (import.meta.env.VITE_API_URL ?? "").replace(/\/+$/, "");
}

export function wsUrl(): string {
  return apiBase().replace(/^http/, "ws") + "/ws";
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(apiBase() + path, init);
  } catch {
    throw new ApiError("network", 0);
  }
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(body?.error ?? "internal", res.status);
  return body as T;
}

export type SharePolicy = "everyone" | "permitted";

export async function createLobby(input: {
  name: string;
  nickname: string;
  password?: string;
  sharePolicy?: SharePolicy;
}): Promise<string> {
  const body: Record<string, string> = { name: input.name, nickname: input.nickname, deviceToken: getDeviceToken() };
  if (input.password) body.password = input.password;
  if (input.sharePolicy) body.sharePolicy = input.sharePolicy;
  const out = await request<{ code: string }>("/api/lobbies", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return out.code;
}

export interface LobbyPreview {
  code: string;
  name: string;
  hasPassword: boolean;
}

export function getLobby(code: string): Promise<LobbyPreview> {
  return request<LobbyPreview>(`/api/lobbies/${encodeURIComponent(code)}`);
}

/** Protocolo do servidor, commit dele e a última versão publicada do app. */
export function getVersion(): Promise<VersionInfo> {
  return request<VersionInfo>("/api/version", { cache: "no-store" });
}
