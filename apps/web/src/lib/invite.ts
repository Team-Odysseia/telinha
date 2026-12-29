/** Alfabeto dos códigos de sala (sem 0/O, 1/I: fáceis de confundir). Igual ao do servidor. */
export const INVITE_ALPHABET = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
export const INVITE_LENGTH = 8;

const valid = new RegExp(`^[${INVITE_ALPHABET}]{${INVITE_LENGTH}}$`);

/**
 * Extrai o código de sala do que a pessoa colou: o código (com minúsculas,
 * espaços ou hífens) ou um link com /l/CODIGO. Devolve null se não for válido.
 */
export function parseInviteCode(input: string): string | null {
  let s = input.trim();
  const link = /\/l\/([^/?#]*)/.exec(s);
  if (link) s = link[1]!;
  else if (s.includes("/")) return null;
  const code = s.replace(/[\s-]/g, "").toUpperCase();
  return valid.test(code) ? code : null;
}
