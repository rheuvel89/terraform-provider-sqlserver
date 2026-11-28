---
name: dependabot-package-updates
description: Weekly review of open Dependabot PRs in terraform-provider-sqlserver. Lists and classifies them (Go modules, GitHub Actions, Terraform providers, SQL Server image digest), triages breaking changes from release notes (safe/breaking/unknown), checks CI, merges the chosen PR branches one set at a time into one date-stamped integration branch (newest version wins on conflicts) and verifies build, unit and acceptance tests. Safe minor/patch/digest updates with green CI are merged into main automatically and, when the provider binary changes, released as the next patch version; majors, breaking and unknown updates wait for the owner.
---

# Processing Dependabot package updates

Use when the repository has open Dependabot PRs (branches `dependabot/*`) and you want one integration branch based on `main` that contains all pending updates, or the subset that matches the owner's filters. Intended to run once a week, after Dependabot's Monday run and after CI has finished on its PRs.

Requires: `git`, Go (the toolchain in `go.mod`; set `GOTOOLCHAIN` to it if the local Go is older), Terraform CLI, Docker (for the acceptance tests), GitHub access (the GitHub MCP tools, for PRs and CI status), web access for release notes, and the repository owner to confirm scope.

## Prerequisites

- Git identity: check `git config user.name` / `git config user.email`. In a scheduled cloud session the environment presets them; use those. If either is unset, **ask the repository owner** which name and email to commit as (unattended: stop and report). Never take them from the last commit author (`git log -1 --format='%an'`): that may be another developer or Dependabot itself, and the commits would be misattributed.
- No private package feeds are involved: Go modules come from the public Go proxy, providers from registry.terraform.io, images from mcr.microsoft.com. If a download is blocked, that is a network/sandbox problem: report it, don't work around it with credentials.
- Stage only the files each merge changes; never `git add .` / `git add -A`. The test fixtures write `.local.env` (contains the SA password), `.terraform/`, state files and `terraform.tfvars`; these are git-ignored and must stay out of commits.
- Never merge, close, approve or comment on the Dependabot PRs themselves, and never send `@dependabot` commands. Once the integration branch is merged into `main`, Dependabot closes the covered PRs itself.
- The only GitHub writes allowed are the ones in step 10, and only for the **auto set**: push `deps/<date>`, open its PR into `main`, merge that PR when its CI is green, and start the `release` workflow. Everything else (majors, `breaking`, `unknown`, red CI) needs the owner.

## How Dependabot is configured here

See `.github/dependabot.yml`. Every ecosystem runs weekly on Monday.

| ecosystem | branch prefix | files touched | PR shape |
|---|---|---|---|
| Go modules | `dependabot/go_modules/` | `go.mod`, `go.sum` | minor+patch grouped (`go-minor-and-patch`); each major on its own |
| GitHub Actions | `dependabot/github_actions/` | `.github/workflows/*.yml` | minor+patch grouped; majors (e.g. `@v7` → `@v8`) on their own |
| Terraform providers | `dependabot/terraform/` | `required_providers` in `test-fixtures/*`, `examples/*` | minor+patch grouped across all directories; majors on their own |
| SQL Server image | `dependabot/docker_compose/` | `docker-compose/docker-compose.yml` | digest bump under the fixed tag `2025-latest` |

Notes:
- Go majors (`/v2` module paths) are **not** proposed by Dependabot. Mention in the report if a direct dependency has a new major, but don't create one.
- `test-fixtures/local` and `test-fixtures/all` read the SQL Server image from `docker-compose/docker-compose.yml`, so a digest PR changes the image CI tests against.
- Terraform lock files (`*.lock.hcl`) are git-ignored, so Terraform PRs only change version constraints.
- The `rheuvel89/sqlserver` provider version in `examples/*`, `docs/index.md` and `README.md` is this provider's own release. Dependabot may bump it in `examples/*`; keep `docs/index.md` and `README.md` in step by hand in the same merge.

## Steps

1. **List all open Dependabot PRs and their branches**
   - List open PRs whose author is `dependabot[bot]` (GitHub MCP `list_pull_requests`). For each, note the number, title, head branch, base SHA, mergeable state, and the result of the **Run tests** workflow on its head SHA.
   - Fetch the branches and look at each:
     ```sh
     git fetch origin main '+refs/heads/dependabot/*:refs/remotes/origin/dependabot/*'
     for b in $(git branch -r | grep -oE 'origin/dependabot/[^ ]+'); do
       git log --oneline origin/main..$b                     # usually one commit
       git diff origin/main...$b --stat                      # touched files
     done
     ```
   - Get the before and after version of every dependency from the diff: `go.mod` `require` lines (direct and `// indirect`), `uses: owner/action@vN` in workflows, `version = "..."` in `required_providers`, and the `image:` line (tag and digest) in the compose file. A grouped PR lists all its dependencies in its body, so use that as the checklist.

2. **Classify major vs minor and triage breaking changes**
   - **Type**:
     - `major`: the leading version number changes (`v7` → `v8`, `~> 5.15` → `~> 6.0`). Go `v0.x` minor bumps (e.g. `golang.org/x/*`, `v0.40` → `v0.41`) count as minor, but read their notes.
     - `minor`: a minor or patch bump.
     - `digest`: the SQL Server image digest changes. To find which CU it is, match the new digest against versioned tags: `curl -sI -H 'Accept: application/vnd.oci.image.manifest.v1+json' https://mcr.microsoft.com/v2/mssql/server/manifests/<tag>` and compare `docker-content-digest`. Candidate tags come from `https://mcr.microsoft.com/v2/mssql/server/tags/list` (`2025-CUn[-GDRn]-ubuntu-*`).
   - **Staleness**: if `git merge-base origin/main origin/$b` is older than `origin/main`, expect conflicts on shared lines. This is common for `go.mod`/`go.sum` when several Go PRs are open at once.
   - **Release notes**, in this order:
     1. the Dependabot PR body (its *Release notes* / *Changelog* / *Commits* sections);
     2. the project's GitHub releases or `CHANGELOG.md`;
     3. for Terraform providers, the provider's `CHANGELOG.md` and upgrade guide (e.g. azurerm "5.0 upgrade guide");
     4. for Go modules, pkg.go.dev and the repo's release page;
     5. for the SQL Server image, Microsoft's SQL Server 2025 CU release notes / KB article.
   - Give **every** PR exactly one flag:
     - `safe`: no breaking changes noted (a compatible patch or minor), **and CI is green**.
     - `breaking`: a major bump, or the notes list removed or changed APIs, resources, arguments, config or behavior that this repo uses.
     - `unknown`: notes unavailable or unclear, mixed signals, or **CI red or still running**. Be conservative when filtering.
   - Check what this repo actually uses: a breaking change matters only if it touches code or config here. For Go, grep `sql/`, `sqlserver/` and `main.go` for the changed API. For providers, grep the fixtures and examples for the changed resources (e.g. `azurerm_mssql_*`, `docker_image`, `docker_container`). For actions, read the inputs used in `.github/workflows/*`. Put what you found in the evidence summary.
   - Produce a **compact** overview table. Keep every column narrow and never put full URLs in the table:

     | # | PR | dependency | from → to | type | CI | flag | evidence |
     |---|----|------------|-----------|------|----|------|----------|
     | 1 | #21 | go-minor-and-patch (7) | see [e1] | 🟢 minor | ✅ | ✅ safe | [e1] |
     | 2 | #22 | actions/checkout | v7 → v8 | 🔴 major | ✅ | ⛔ breaking | [e2] |
     | 3 | #23 | mssql/server:2025-latest | 05644da → 1a2b3c4 | 🔵 digest | ✅ | ✅ safe | [e3] |

     - Icons: type 🔴 `major`, 🟢 `minor`, 🔵 `digest`; CI ✅ green, ❌ red, ⏳ running; flag ✅ `safe`, ⛔ `breaking`, ❓ `unknown`.
     - For grouped PRs, give the group name and the number of dependencies, and list each `dependency from → to` in its evidence line.
     - Cite evidence with short keys (`[e1]`, `[e2]`, …) and add a **Markdown bullet list directly below the table**, one line per update: the `[eN]` key, the URL, then a **one-line summary** of what changed and what breaks (or `no breaking changes`), so the owner can scan it without opening the notes. Use real list items. Never use `[eN]: url` link-reference definitions: renderers consume them and don't display them. (These example lines are illustrative, not real release notes.)
       - `[e1]` — https://github.com/Azure/azure-sdk-for-go/releases — azcore 1.24.0 → 1.25.0, azidentity 1.15.0 → 1.16.0, …: no breaking changes; `ClientSecretCredential` and `GetToken` unchanged.
       - `[e2]` — https://github.com/actions/checkout/releases — new Node runtime, no input changes; our workflows use only default inputs, so no change needed here.
       - `[e3]` — KB50xxxxx — digest is `2025-CU10-ubuntu-22.04` (17.0.xxxx.x); security fixes, no behavior changes noted.
     - Use short names only: the PR number, a bare module/action/provider name, bare versions, and short digests (first 7 hex characters).

3. **Ask the repository owner (both questions, for everything outside the auto set)**
   - Merge minor version changes only, major version changes only, or both? Digest updates go with minor unless the owner says otherwise.
   - Include updates with breaking changes (yes/no)?

   Apply the filters to the flagged overview. When breaking changes are declined, drop the `breaking` PRs and treat `unknown` as breaking unless the owner rules otherwise. Never include a PR with red CI without the owner's explicit OK.

   **Auto set (no questions needed).** The owner has pre-approved every PR that is type 🟢 `minor` or 🔵 `digest`, flagged ✅ `safe` (which implies green CI) and mergeable. Process the auto set through steps 4–10 without asking, on its own `deps/<date>` branch.

   Everything else (🔴 `major`, ⛔ `breaking`, ❓ `unknown`, red or running CI) stays out of the auto set. List it in the report with the two questions above. If someone is answering, a second integration branch `deps/<date>-major` can follow once they reply; that branch is never merged automatically (stop after step 9 and let the owner decide).

   If you run unattended and the auto set is empty, stop here: post the overview and the questions as your result, and don't create or push any branch.

4. **Create the integration branch**
   ```sh
   git switch -c deps/$(date +%Y%m%d) origin/main
   ```
   Don't name it `dependabot/...`; that prefix belongs to Dependabot.

5. **Merge one PR branch at a time, as sets, committing after each**
   ```sh
   git merge --no-ff origin/dependabot/<ecosystem>/<branch> -m "merge: dependabot <group>: <dependency> <old> → <new>[; <dependency> <old> → <new>…]"
   ```
   - Use this **fixed commit format** on every merge so release notes can be generated from the commit messages. Each commit is unambiguously a Dependabot upgrade, names every upgraded dependency with its exact old and new version, and is regex-parseable (`^merge: dependabot ([^:]+): (.+)$`, items `<dependency> <from> → <to>`). `<group>` is the Dependabot group name, or the ecosystem for an ungrouped PR (`go`, `actions`, `terraform`, `docker`). Examples:
     - `merge: dependabot go-minor-and-patch: github.com/Azure/azure-sdk-for-go/sdk/azcore 1.24.0 → 1.25.0; github.com/microsoft/go-mssqldb 1.12.0 → 1.12.1`
     - `merge: dependabot actions: actions/checkout v7 → v8`
     - `merge: dependabot docker: mcr.microsoft.com/mssql/server:2025-latest 05644da → 1a2b3c4 (2025-CU10)`
   - Keep families together, so none ends up half-upgraded:
     - `github.com/Azure/azure-sdk-for-go/sdk/*` (azcore, azidentity, internal);
     - `github.com/hashicorp/terraform-plugin-*` and `github.com/hashicorp/go-*`, which it pins;
     - `google.golang.org/grpc` with `google.golang.org/protobuf`;
     - `golang.org/x/*`;
     - `go.opentelemetry.io/*`;
     - a provider across every fixture and example directory.

     Dependabot's groups usually cover this. If a PR bumps only part of a family, bring the rest to the same version in the same merge.
   - `--no-ff` guarantees one commit per merged set. Commit after each merged set before starting the next.

6. **Conflict rule: dependency versions**. Never take the whole `ours` or `theirs` side. Compare **per dependency** and keep the newest version of each.
   - `go.mod`: resolve the `require` lines per module, newest wins. A block that keeps `ours` for one module and `theirs` for another is normal. Bump the `go`/`toolchain` directive only if a dependency requires it.
   - `go.sum`: **don't hand-merge it.** Take either side, then regenerate it:
     ```sh
     go mod tidy && go mod verify
     git diff origin/main -- go.mod   # no module may end up older than on main or on any merged PR
     ```
     Minimal version selection can raise indirect dependencies during `tidy`. That's expected; downgrades are not.
   - Workflows: keep the newest `@vN` per action.
   - `required_providers`: keep the newest constraint per provider, and the same constraint in every directory.
   - `docker-compose.yml`: keep the newest digest for the tag. If unsure which is newer, compare it with the current `2025-latest` digest from the registry.

7. **After resolving**
   ```sh
   git diff --name-only --diff-filter=U                       # must be empty
   git grep -n '<<<<<<<\|>>>>>>>' -- <resolved files>         # no markers
   git add <only the conflict files> go.sum && git commit
   ```
   Check that the auto-merged files kept the expected versions: one version per Azure SDK module, the same provider constraint in every fixture, and the same action versions in `tests.yml` and `release.yml`.

8. **Then do a full build and all tests**
   ```sh
   go build ./... && go vet ./...
   make test                                       # unit tests
   for d in test-fixtures/local test-fixtures/all examples/*; do
     (cd $d && terraform init -backend=false -upgrade -input=false >/dev/null && terraform validate) || echo "FAILED: $d"
   done
   make docker-start                               # SQL Server from docker-compose/docker-compose.yml
   TESTARGS=-count=1 make testacc-local            # acceptance tests (~10 min)
   make docker-stop
   ```
   - Expect 0 failures. Azure-only acceptance tests skip without Azure credentials; that's normal.
   - The unit tests need the `terraform` CLI on `PATH` (or `TF_ACC_TERRAFORM_PATH`), because the SDK test harness drives the real CLI.
   - Wait until `docker logs mssql` shows `Recovery is complete` before starting the acceptance tests.
   - If a provider bump changes a resource (e.g. azurerm `mssql_*`), `terraform validate` on `test-fixtures/all` is the check, because the Azure fixture can't be applied without credentials. Say so in the report.
   - For a GoReleaser or `release.yml` change, also run `goreleaser check`. Releases only run on a tag, so the real test happens at the next release.

9. **Report**: repeat the overview table with flags and evidence in the step 2 format, including the evidence list below it. Then give the result per PR or set (clean or conflict, and which version won), the build, vet, unit, validate and acceptance results with pass/skip/fail counts, and any blockers.

   Don't push without a green build and test run. For the auto set, continue with step 10. For anything else, push the branch and tell the owner it's ready for a PR; open the PR only if they ask.

10. **Auto set only: merge into `main` and release**
    Stop at the first failure, leave everything as it is (don't close the PR, don't delete the branch) and report.
    - Re-check that every merged Dependabot PR still meets the auto-set rule, and that `origin/main` hasn't moved since step 4 (if it has, rebuild the branch from step 4).
    - Push `deps/<date>` and open a PR into `main` (GitHub MCP `create_pull_request`):
      - title `deps: weekly Dependabot updates <YYYY-MM-DD>`;
      - body: the overview table and evidence list from step 2 for the merged PRs, the test results from step 8, and plain references to the merged Dependabot PRs (`#21, #23`, no `Closes` keyword); Dependabot closes those itself.
    - Wait for the **Run tests** workflow on the PR's head SHA to finish (~12 min; check `actions_list` / the PR's check runs every few minutes, don't busy-loop). Red: stop and report, don't merge.
    - Merge it with the **merge** method (`merge_pull_request`, `merge_method: merge`), never squash or rebase: the `merge: dependabot …` commits must reach `main` unchanged for the release notes.
    - **Release, only if all of these hold:**
      - the merged set changed `go.mod` or `go.sum` (actions, Terraform fixture and image updates don't change the provider binary, so they don't need a release);
      - every commit on `main` since the latest `v*` tag is a dependency merge: `git log --oneline $(git describe --tags --abbrev=0 origin/main)..origin/main` shows only `merge: dependabot …` commits, Dependabot commits and merges of `deps/*` PRs. Any other commit means unreleased work by the owner: don't release, say so in the report;
      - the **Run tests** run on `main` for the merge commit is green.

      Then start the `release` workflow on `main` with `bump: patch` (GitHub MCP `actions_run_trigger`, method `run_workflow`, workflow `release.yml`, ref `main`). It tags the next patch version and runs GoReleaser (~5 min). Check that the run succeeds and that the GitHub release has 11 zip files, `SHA256SUMS` and `SHA256SUMS.sig`.
    - Report: the PR link, the merge commit, the released version (or why there was no release), and the non-auto PRs still waiting for the owner.

## Gotchas

- Dependabot PRs are based on the `main` of Monday morning. When several Go PRs are open, each one rewrites `go.mod`/`go.sum`, so merging the second one conflicts. Resolve `go.mod` per line and regenerate `go.sum` with `go mod tidy`; never pick one side of `go.sum`'s hashes.
- Dependabot rebases its own PRs when `main` changes. A force-pushed branch is normal, so re-fetch before merging.
- A green Dependabot PR on its own is not proof the set is green: two individually green Go bumps can still clash through minimal version selection. That's why step 8 reruns everything on the integration branch.
- Major action bumps often change the Node runtime rather than inputs. Check whether the runners in use (`ubuntu-latest`, `ubuntu-22.04`) support it; that's usually all there is to it.
- azurerm and azuread majors rename or remove resources and arguments, and the fixtures use `azurerm_mssql_server`, `azurerm_mssql_database`, `azurerm_mssql_firewall_rule` and `azuread_group`. Check the upgrade guide against them.
- If stray untracked files were committed (`.local.env`, `.terraform/`, state, `terraform.tfvars`), and the branch isn't pushed yet, drop them with `git rm --cached <paths>` and amend the merge commit. Never `reset --hard` while the mssql container or its fixture state is live in the working tree. If the branch was already pushed, stop and tell the owner before rewriting history, and treat the SA password in `.local.env` as exposed.
- The auto set is only as good as the triage. When the notes of a minor release mention deprecations, behavior changes or migrations that touch this repo, flag it `unknown` so it waits for the owner instead of shipping in a release.
- Release-note triage: majors are usually obvious, but check minors too. Go `v0.x` modules and the Terraform plugin SDK sometimes change behavior in a minor release. When in doubt, flag `unknown` and raise it with the owner.
