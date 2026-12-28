import { afterEach, describe, expect, it } from "vitest"
import { cleanup, render } from "@testing-library/react"
import YamlEditor from "./YamlEditor"

afterEach(cleanup)

function colors(source: string) {
  const { container } = render(<YamlEditor value={source} readOnly />)
  const copy = container.querySelector("pre")!
  // The coloured copy must hold the same text, or it drifts from the caret.
  expect(copy.textContent).toBe(source)
  return Object.fromEntries(
    [...copy.querySelectorAll("span")].map((span) => [
      span.textContent,
      span.className,
    ]),
  )
}

describe("YamlEditor", () => {
  it("colours keys, strings, numbers and comments", () => {
    const found = colors(
      'tunnels: # ours\n  - name: "web"\n    port: 3000\ngroups:\n  all: [web, api]\n',
    )
    expect(found.tunnels).toBe("text-code-key")
    expect(found.port).toBe("text-code-key")
    expect(found['"web"']).toBe("text-code-string")
    expect(found["3000"]).toBe("text-code-number")
    expect(found["# ours"]).toContain("italic")
  })

  it("leaves digits and hashes inside a value alone", () => {
    const found = colors("name: web-3000\nhost: 127.0.0.1\npath: a#b")
    expect(Object.keys(found).sort()).toEqual([":", "host", "name", "path"])
  })
})
