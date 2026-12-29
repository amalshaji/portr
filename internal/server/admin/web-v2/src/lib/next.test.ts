import { describe, expect, it } from "vitest"
import { readNext } from "./next"

const read = (next: string) => readNext(`?next=${encodeURIComponent(next)}`)

describe("readNext", () => {
  it("keeps the whole address of a page on this server", () => {
    expect(read("/cli/login?port=1&name=a%20b#top")).toBe(
      "/cli/login?port=1&name=a%20b#top",
    )
  })

  it.each([
    "https://evil.example",
    "//evil.example",
    "/\\evil.example",
    "/\t/evil.example",
    "/.//evil.example",
    "javascript:alert(1)",
    "acme/overview",
    "",
  ])("ignores %j", (next) => {
    expect(read(next)).toBeNull()
  })

  it("is empty without a next page", () => {
    expect(readNext("?code=no-code")).toBeNull()
  })
})
