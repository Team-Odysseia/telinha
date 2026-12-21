// Identidade do dispositivo: o Telinha não tem contas, só um token aleatório
// guardado no navegador e o último nickname usado.

const TOKEN_KEY = "telinha.deviceToken";
const NICK_KEY = "telinha.nickname";

function base64url(bytes: Uint8Array): string {
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function getDeviceToken(): string {
  let tok = localStorage.getItem(TOKEN_KEY);
  if (!tok) {
    const bytes = new Uint8Array(32);
    crypto.getRandomValues(bytes);
    tok = base64url(bytes);
    localStorage.setItem(TOKEN_KEY, tok);
  }
  return tok;
}

export function getNickname(): string {
  return localStorage.getItem(NICK_KEY) ?? "";
}

export function setNickname(n: string): void {
  localStorage.setItem(NICK_KEY, n.trim());
}

/** Devolve a mensagem de erro, ou null se o nickname é válido. */
export function validateNickname(n: string): string | null {
  const t = n.trim();
  const len = [...t].length;
  if (len === 0) return "Escolha um nickname.";
  if (len > 24) return "O nickname pode ter no máximo 24 caracteres.";
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f-\u009f]/.test(t)) return "O nickname tem caracteres inválidos.";
  return null;
}
