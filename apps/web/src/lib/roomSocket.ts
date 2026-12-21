import type { Envelope, Error as ProtoError, JoinRequest, Removed } from "@telinha/protocol";
import { wsUrl } from "./api";
import { getDeviceToken } from "./device";

export type SocketStatus = "connecting" | "open" | "reconnecting" | "closed";

export type EndReason =
  | { kind: "join_failed"; error: ProtoError }
  | { kind: "removed"; reason: string }
  | { kind: "closed_by_user" };

export interface RoomSocketOptions {
  code: string;
  nickname: string;
  password?: string;
  WebSocketImpl?: typeof WebSocket;
  backoffMs?: number[];
  /** Tentativas sem nunca ter entrado antes de desistir (servidor fora, WS bloqueado…). */
  maxPreJoinAttempts?: number;
}

const CLOSE_JOIN_FAILED = 4001;
const CLOSE_REMOVED = 4002;

/**
 * Conexão de uma sala. Entra com `join`, repassa os envelopes e reconecta
 * sozinha em quedas de rede — mas não quando a entrada foi recusada (4001) ou
 * a pessoa foi removida (4002): reconectar ali criaria loops (ex.: duas abas).
 */
export class RoomSocket {
  private ws: WebSocket | null = null;
  private attempt = 0;
  private joined = false;
  private gotState = false; // a conexão atual já recebeu room_state?
  private preJoinFailures = 0;
  private ended = false;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private pendingError: ProtoError | null = null;
  private pendingRemoved: string | null = null;
  private password: string | undefined;

  private envelopeCbs: ((e: Envelope) => void)[] = [];
  private statusCbs: ((s: SocketStatus) => void)[] = [];
  private endCbs: ((r: EndReason) => void)[] = [];

  constructor(private opts: RoomSocketOptions) {
    this.password = opts.password;
  }

  onEnvelope(cb: (e: Envelope) => void) {
    this.envelopeCbs.push(cb);
  }
  onStatus(cb: (s: SocketStatus) => void) {
    this.statusCbs.push(cb);
  }
  onEnd(cb: (r: EndReason) => void) {
    this.endCbs.push(cb);
  }

  connect(): void {
    if (this.ended) return;
    this.setStatus(this.attempt === 0 && !this.joined ? "connecting" : "reconnecting");
    const Impl = this.opts.WebSocketImpl ?? WebSocket;
    const ws = new Impl(wsUrl());
    this.ws = ws;
    this.pendingError = null;
    this.pendingRemoved = null;
    this.gotState = false;

    ws.onopen = () => {
      const join: JoinRequest = {
        lobbyCode: this.opts.code,
        nickname: this.opts.nickname,
        deviceToken: getDeviceToken(),
      };
      if (this.password !== undefined) join.password = this.password;
      ws.send(JSON.stringify({ type: "join", payload: join }));
    };

    ws.onmessage = (ev: MessageEvent) => {
      let env: Envelope;
      try {
        env = JSON.parse(String(ev.data));
      } catch {
        return;
      }
      if (env.type === "room_state") {
        this.joined = true;
        this.gotState = true;
        this.attempt = 0;
        // Reconexões dentro da tolerância dispensam a senha; não a reenviamos.
        this.password = undefined;
        this.setStatus("open");
      } else if (env.type === "error" && !this.gotState) {
        this.pendingError = env.payload as ProtoError;
      } else if (env.type === "removed") {
        this.pendingRemoved = (env.payload as Removed).reason;
      }
      for (const cb of this.envelopeCbs) cb(env);
    };

    ws.onclose = (ev: CloseEvent) => {
      if (this.ws !== ws || this.ended) return;
      this.ws = null;
      if (ev.code === CLOSE_JOIN_FAILED && this.pendingError) {
        this.finish({ kind: "join_failed", error: this.pendingError });
      } else if (ev.code === CLOSE_REMOVED || this.pendingRemoved) {
        this.finish({ kind: "removed", reason: this.pendingRemoved ?? ev.reason });
      } else if (ev.code === CLOSE_JOIN_FAILED) {
        this.finish({ kind: "join_failed", error: { code: ev.reason || "internal", message: "" } });
      } else if (!this.joined && ++this.preJoinFailures >= (this.opts.maxPreJoinAttempts ?? 5)) {
        this.finish({ kind: "join_failed", error: { code: "network", message: "" } });
      } else {
        this.scheduleReconnect();
      }
    };
  }

  send(type: string, payload?: unknown): void {
    if (this.ws && this.ws.readyState === 1) {
      this.ws.send(JSON.stringify(payload === undefined ? { type } : { type, payload }));
    }
  }

  close(): void {
    if (this.ended) return;
    const ws = this.ws;
    this.finish({ kind: "closed_by_user" });
    ws?.close(1000, "tchau");
  }

  private scheduleReconnect() {
    const backoff = this.opts.backoffMs ?? [1000, 2000, 4000, 8000, 10000];
    const delay = backoff[Math.min(this.attempt, backoff.length - 1)]!;
    this.attempt++;
    this.setStatus("reconnecting");
    this.timer = setTimeout(() => {
      this.timer = null;
      this.connect();
    }, delay);
  }

  private finish(r: EndReason) {
    this.ended = true;
    if (this.timer) clearTimeout(this.timer);
    this.ws = null;
    this.setStatus("closed");
    for (const cb of this.endCbs) cb(r);
  }

  private setStatus(s: SocketStatus) {
    for (const cb of this.statusCbs) cb(s);
  }
}
