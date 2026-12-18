import { IntlMessageFormat } from "intl-messageformat";
import { expect, test } from "vitest";
import en from "./en.json";
import fr from "./fr.json";

test("French profile messages cover the English keys and accept the same arguments", () => {
  function check(messages: Record<string, unknown>, path: string[]) {
    for (const [key, message] of Object.entries(messages)) {
      const keys = [...path, key];
      if (typeof message === "string") {
        const translated = keys.reduce<unknown>((obj, k) => (obj as Record<string, unknown>)?.[k], fr);
        expect(translated, keys.join(".")).toMatch(/\S/);
        const format = new IntlMessageFormat(translated as string, "fr");
        expect(() => format.format({ system: "mm", currentValue: true, type: true })).not.toThrow();
      } else {
        check(message as Record<string, unknown>, keys);
      }
    }
  }
  check(en.profile, ["profile"]);
});
