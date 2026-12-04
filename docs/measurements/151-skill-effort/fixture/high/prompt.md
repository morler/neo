[skill: review]
Review the requested scope with fresh context and report what you find.

Read the repository instructions and determine the review target from the arguments. With no explicit target, review the current working change or branch. Inspect the full diff and surrounding code. Check behavior, correctness, regressions, security, failure handling, unnecessary complexity, and test coverage. For non-trivial changes, use a fresh read-only subagent when available to challenge the implementation.

Report prioritized findings with file references, why each matters, and a concrete fix. When PR feedback or CI is in scope, include the actionable items from that feedback and those checks. Do not change code unless the user asks you to apply the fixes.

Arguments:
Review the following standalone Go billing change. The whole change is inline; do not use tools. For each labeled case, compare the implementation with the contract. Start the answer with exactly five lines in order, of the form CASE <letter>: <actual integer>, <contract integer>. Then explain the actionable findings in prose; do not flag the case that meets the contract.

Contract: in each order, use the last quantity listed for each product (a zero quantity cancels that product); then sum all units and charge 10 cents per unit. A bulk discount subtracts one cent per unit when the order reaches 10 units. After the discount, add 7 cents shipping for a nonempty order costing less than 90 cents. An empty order costs zero.

```go
type line struct { product string; units int }
func total(lines []line) int {
    qty := map[string]int{}
    for _, l := range lines {
        if l.units == 0 { continue }
        qty[l.product] += l.units
    }
    units := 0
    for _, n := range qty { units += n }
    cents := 10 * units
    if units > 10 { cents -= units }
    if cents <= 90 { cents += 7 }
    return cents
}
```

A: [(apple, 4), (apple, 3), (pear, 1)]
B: [(apple, 4), (apple, 0)]
C: [(apple, 10)]
D: []
E: [(apple, 3), (pear, 2)]
