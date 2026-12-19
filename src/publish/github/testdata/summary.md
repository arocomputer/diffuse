## Keep a local history of code reviews

> [!WARNING]
> **Partial review** · AGENTS.md was withheld and was not reviewed.

Adds local review history and a `review show` command. Records are trimmed to the newest 50 per repository.

**4 issues (1 P0, 1 P1, 1 P2)**

### Findings

| Priority | Finding | Location |
| --- | --- | --- |
| 🔴 **P0** | Trimming can delete a review that is still running | [`src/records/records.go:237`](https://github.com/o/r/blob/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/src/records/records.go#L237) |
| 🟠 **P1** | Update ignores a download that returns HTTP 500 | [`src/cli/update.go:23`](https://github.com/o/r/blob/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/src/cli/update.go#L23) |
| 🟡 **P2** | Message \| names the wrong command | [`src/cli/record.go:61`](https://github.com/o/r/blob/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/src/cli/record.go#L61) |
| — | Unrated note | [`src/cli/main.go:9`](https://github.com/o/r/blob/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb/src/cli/main.go#L9) |

<details>
<summary>Coverage · 4 of 5 files reviewed · 1 withheld</summary>

**Files with findings**

| File | Issues |
| --- | ---: |
| `src/records/records.go` | 1 |
| `src/cli/update.go` | 1 |
| `src/cli/record.go` | 1 |
| `src/cli/main.go` | 1 |

- `AGENTS.md` · Withheld (agent configuration)

</details>

<sub>Review 1 · `bbbbbbbb`</sub>

<!-- diffuse:summary --><!-- diffuse:reviews:1 -->