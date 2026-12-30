export interface AppLobby {
  code: string;
  name: string;
  nickname: string;
  canShare: boolean;
  streaming: boolean;
  busyBy?: string;
}

export interface UiState {
  paired: boolean;
  connected: boolean;
  lobby: AppLobby | null;
  streaming: "idle" | "starting" | "live";
  /** id da fonte em transmissão */
  source: string | null;
  viewers: number;
  idleWarning: number | null;
  error: string | null;
  warning: string | null;
  /** "dev" em build local */
  appVersion: string;
  latestApp: string | null;
  protocolMismatch: boolean;
  /** camada 360p ligada agora */
  lowLayer: boolean;
  contentMode: ContentMode;
}

export type ContentMode = "motion" | "text";

export interface AudioApp {
  id: string;
  name: string;
  playing: boolean;
}

export type AudioMode = "auto" | "none" | "system" | "apps";

export interface Source {
  id: string;
  kind: "screen" | "window";
  title: string;
}

export interface StreamStats {
  highKbps: number;
  lowKbps: number | null;
  fps: number;
  droppedFps: number;
  limitation: "none" | "cpu" | "bandwidth" | "other";
  codec: string;
  encoder: string;
  width: number;
  height: number;
  encodeMs: number;
  captureMs: number;
}

export interface UpdateCheck {
  status: "latest" | "dev" | "needs_confirm" | "error";
  current: string;
  latest: string | null;
  message: string | null;
}

export interface UpdateProgress {
  downloaded: number;
  total: number | null;
}

export interface SparkSeries {
  label: string;
  /** cor CSS (ex.: var(--color-accent)) */
  color: string;
  values: (number | null)[];
}
