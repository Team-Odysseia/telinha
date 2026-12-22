// RTCPeerConnection controlável para testes (jsdom não tem WebRTC).
export class FakeRTCPeerConnection {
  static instances: FakeRTCPeerConnection[] = [];
  static reset() {
    FakeRTCPeerConnection.instances = [];
  }

  calls: { method: string; arg?: unknown }[] = [];
  transceivers: { mid: string; kind: string; init?: RTCRtpTransceiverInit }[] = [];
  localDescription: RTCSessionDescriptionInit | null = null;
  remoteDescription: RTCSessionDescriptionInit | null = null;
  iceGatheringState: RTCIceGatheringState = "complete";
  connectionState: RTCPeerConnectionState = "new";
  closed = false;
  ontrack: ((ev: { track: unknown; streams: unknown[] }) => void) | null = null;
  onconnectionstatechange: (() => void) | null = null;
  private listeners: Record<string, (() => void)[]> = {};

  constructor(public config: RTCConfiguration) {
    FakeRTCPeerConnection.instances.push(this);
  }

  addTransceiver(track: { kind: string } | string, init?: RTCRtpTransceiverInit) {
    const kind = typeof track === "string" ? track : track.kind;
    const t = { mid: String(this.transceivers.length), kind, init };
    this.transceivers.push(t);
    this.calls.push({ method: "addTransceiver", arg: { kind, init } });
    return t;
  }
  async createOffer() {
    return { type: "offer" as const, sdp: "LOCAL-OFFER" };
  }
  async createAnswer() {
    return { type: "answer" as const, sdp: "LOCAL-ANSWER" };
  }
  async setLocalDescription(d: RTCSessionDescriptionInit) {
    this.localDescription = d;
    this.calls.push({ method: "setLocalDescription", arg: d });
  }
  async setRemoteDescription(d: RTCSessionDescriptionInit) {
    this.remoteDescription = d;
    this.calls.push({ method: "setRemoteDescription", arg: d });
  }
  stats: Record<string, unknown>[] = [];
  async getStats() {
    return new Map(this.stats.map((s, i) => [String(i), s]));
  }
  addEventListener(type: string, cb: () => void) {
    (this.listeners[type] ??= []).push(cb);
  }
  removeEventListener(type: string, cb: () => void) {
    this.listeners[type] = (this.listeners[type] ?? []).filter((x) => x !== cb);
  }
  close() {
    this.closed = true;
    this.connectionState = "closed";
  }

  // Ações dos testes.
  fail() {
    this.connectionState = "failed";
    this.onconnectionstatechange?.();
    for (const cb of this.listeners["connectionstatechange"] ?? []) cb();
  }
  connect() {
    this.connectionState = "connected";
    this.onconnectionstatechange?.();
    for (const cb of this.listeners["connectionstatechange"] ?? []) cb();
  }
}
