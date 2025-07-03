import crypto from "crypto";
import { strict as assert } from "assert";

export function remove<T>(array: T[], element: T) {
  const index = array.indexOf(element);
  if (index === -1) {
    return false;
  }
  array.splice(index, 1);
  return true;
}

export async function suppress<T>(promise: Promise<T>): Promise<T | null> {
  try {
    return await promise;
  } catch (e) {
    console.error("promise failed", e);
    return null;
  }
}

export function sleep(timeMs: number): Promise<void> {
  assert.ok(timeMs >= 0);

  return new Promise((resolve) => {
    setTimeout(resolve, timeMs);
  });
}

export function randomId(len: number): string {
  assert.ok(len > 0);

  return crypto
    .randomBytes(len / 2)
    .toString("hex")
    .padStart(len, "0");
}

export function textToBase64(text: string): string {
  return Buffer.from(text).toString("base64");
}

export function base64ToText(base64: string): string {
  return Buffer.from(base64, "base64").toString("utf8");
}
