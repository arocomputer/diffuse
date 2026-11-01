**Partial review · 4 issues found** in 4 of 5 files · 🔴 1 P0 · 🟠 1 P1 · 🟡 1 P2

AGENTS.md was withheld and was not reviewed.

**What this PR does**

Adds local review history and a `review show` command. Records are trimmed to the newest 50 per repository.

| Severity | Location | Issue |
| --- | --- | --- |
| 🔴 P0 | `src/records/records.go:237` | Trimming can delete a review that is still running |
| 🟠 P1 | `src/cli/update.go:23` | Update ignores a download that returns HTTP 500 |
| 🟡 P2 | `src/cli/record.go:61` | Message \| names the wrong command |
|  | `src/cli/main.go:9` | Unrated note |

<details>
<summary>4 of 5 files reviewed, 1 file withheld</summary>

- `AGENTS.md` (agent configuration)

</details>

Reviews 1 · last reviewed bbbbbbbb

<!-- diffuse:summary --><!-- diffuse:reviews:1 -->