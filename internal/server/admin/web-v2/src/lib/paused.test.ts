import { describe, expect, it } from "vitest"
import type { TeamPlan } from "@/types"
import { planProblem } from "./paused"

const data = (used: number) => ({
  used: used * 1e9,
  limit: 50e9,
  period_start: "2026-12-10T12:00:00Z",
  period_end: "2027-01-10T12:00:00Z",
})
const team = {
  plan: { id: "team" },
  overdue: false,
  pauses_at: null,
  data: data(1),
} as TeamPlan
const late = { ...team, overdue: true, pauses_at: "2027-01-03T12:00:00Z" }

describe("planProblem", () => {
  it("finds nothing wrong with a paid plan, or without any", () => {
    expect(planProblem(team, "Acme")).toBeNull()
    expect(planProblem({ ...team, plan: null, data: null }, "Acme")).toBeNull()
  })

  it("warns before a failed payment pauses tunnels, and says when it has", () => {
    expect(planProblem(late, "Acme")).toMatchObject({
      paused: false,
      text: "Tunnels pause on 3 January unless it is paid.",
    })
    expect(
      planProblem({ ...late, plan: null, data: null }, "Acme"),
    ).toMatchObject({
      paused: true,
      text: expect.stringContaining("stopped on 3 January"),
    })
  })

  it("says when the data is used up, also while a payment is late", () => {
    const text =
      "Acme has used all 50 GB of this month’s data. Tunnels start again on 10 January. You won’t be charged extra."
    for (const plan of [team, late]) {
      expect(planProblem({ ...plan, data: data(50) }, "Acme")).toMatchObject({
        paused: true,
        text,
        action: "See usage",
      })
    }
    expect(
      planProblem(
        {
          ...team,
          plan: { id: "solo" } as TeamPlan["plan"],
          data: data(50),
        },
        "Acme",
      ),
    ).toMatchObject({
      text: expect.stringContaining("or as soon as you move to Team"),
      action: "Compare plans",
    })
  })
})
