import { beforeEach, describe, expect, it } from "vitest";
import { getDeviceToken, getNickname, setNickname, validateNickname } from "./device";

describe("device", () => {
  beforeEach(() => localStorage.clear());

  it("cria o token uma vez e reaproveita", () => {
    const a = getDeviceToken();
    const b = getDeviceToken();
    expect(a).toBe(b);
    expect(a).toMatch(/^[A-Za-z0-9_-]{43}$/);
    expect(localStorage.getItem("telinha.deviceToken")).toBe(a);
  });

  it("lembra o nickname", () => {
    expect(getNickname()).toBe("");
    setNickname("ana");
    expect(getNickname()).toBe("ana");
  });

  it("valida o nickname", () => {
    expect(validateNickname("")).not.toBeNull();
    expect(validateNickname("   ")).not.toBeNull();
    expect(validateNickname("a".repeat(25))).not.toBeNull();
    expect(validateNickname("a\nb")).not.toBeNull();
    expect(validateNickname("  ana ")).toBeNull();
    expect(validateNickname("😀".repeat(24))).toBeNull();
  });
});
