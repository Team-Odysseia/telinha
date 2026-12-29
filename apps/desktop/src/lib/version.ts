/** Partes numéricas de "0.1.N" (aceita "v" na frente); null se não for semver simples. */
function parse(v: string): number[] | null {
  const m = /^v?(\d+)\.(\d+)\.(\d+)$/.exec(v.trim());
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
}

/** true se `latest` for maior que `current`. Nunca avisa para build "dev" ou versões fora do formato. */
export function isNewer(latest: string | null | undefined, current: string | null | undefined): boolean {
  if (!latest || !current || current === "dev") return false;
  const a = parse(latest);
  const b = parse(current);
  if (!a || !b) return false;
  for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] > b[i];
  return false;
}
