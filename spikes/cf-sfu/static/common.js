// Spike descartável — utilidades compartilhadas.
export async function api(path, body) {
  const res = await fetch(path, body === undefined ? {} : {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  });
  const json = await res.json();
  if (!res.ok) throw new Error(`${path}: ${res.status} ${JSON.stringify(json)}`);
  return json;
}

export async function newPC() {
  const ice = await api("/api/ice");
  return new RTCPeerConnection({ iceServers: ice.iceServers, bundlePolicy: "max-bundle" });
}

export function iceDone(pc) {
  if (pc.iceGatheringState === "complete") return Promise.resolve();
  return new Promise((r) => {
    const t = setTimeout(r, 3000);
    pc.addEventListener("icegatheringstatechange", () => {
      if (pc.iceGatheringState === "complete") { clearTimeout(t); r(); }
    });
  });
}

// Código de barras com o timestamp (44 bits) no topo do quadro, para medir latência.
export const BITS = 44, BLOCK = 28;
export function drawStamp(ctx, ms) {
  let v = BigInt(ms);
  for (let i = 0; i < BITS; i++) {
    ctx.fillStyle = (v & 1n) ? "#fff" : "#000";
    ctx.fillRect(i * BLOCK, 0, BLOCK, BLOCK);
    v >>= 1n;
  }
}
export function readStamp(ctx) {
  const row = ctx.getImageData(0, BLOCK / 2, BITS * BLOCK, 1).data;
  let v = 0n;
  for (let i = BITS - 1; i >= 0; i--) {
    const p = (i * BLOCK + BLOCK / 2) * 4;
    const lum = (row[p] + row[p + 1] + row[p + 2]) / 3;
    v = (v << 1n) | (lum > 128 ? 1n : 0n);
  }
  return Number(v);
}
