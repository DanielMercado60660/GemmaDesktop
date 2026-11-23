import { it, expect } from "vitest";
import { formatBytes } from "../../src/components/ui";

it("rolls a size that rounds to 1024 of a unit over to the next unit", () => {
  expect(formatBytes(1024 ** 2 - 1)).toBe("1.0 MB");
  expect(formatBytes(1024 ** 3 - 1)).toBe("1.0 GB");
});

it("leaves sizes away from a unit boundary unchanged", () => {
  expect(formatBytes(0)).toBe("—");
  expect(formatBytes(1023)).toBe("1023 B");
  expect(formatBytes(1024)).toBe("1 KB");
  expect(formatBytes(1536 * 1024)).toBe("1.5 MB");
  expect(formatBytes(1024 ** 3)).toBe("1.0 GB");
  expect(formatBytes(2000 * 1024 ** 4)).toBe("2000.0 TB");
});
