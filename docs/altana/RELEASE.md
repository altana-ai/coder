# Altana Coder fork: how this fork works

This is Altana's fork of `coder/coder`. We use it to **build patched Coder
server binaries** that our infrastructure installs, and to **propose those
patches upstream**. It is a public fork of public code; nothing Altana-specific
lives in the source or the binaries.

The whole design goal is to carry small patches and publish binaries **without
ever blocking our ability to pull in new upstream versions.** That is achieved
by keeping the three concerns on separate branches.

## Branch model

| Branch | What it is | Rule |
| --- | --- | --- |
| `main` | Exact mirror of `coder/coder:main` | **Never commit here.** Fast-forward-sync from upstream only. This is the clean base everything rebases onto. |
| `release-ci` | Repo **default branch**. `main` plus the build workflow (`.github/workflows/build-release.yml`), the fork PR checks (`.github/workflows/altana-ci.yaml` and `altana-ci-jobs.yaml`, see [CI](#ci)), Coder's release signing key (`.github/coder-release-signing-key.asc`), the fork docs (`docs/altana/`) and the agent rules (`.claude/CLAUDE.md`) | Holds the build tooling and fork docs only. GitHub requires a dispatchable workflow to live on the default branch, which is why anything custom sits here. None of these files exist upstream, so merging `main` in stays conflict-free. |
| `patch/altana-v<version>` | One upstream release tag (`v<version>`) plus the CI caller (`.github/workflows/altana-ci.yaml`) and every patch we carry, one commit per patch | What we build. Cut from a `coder/coder` tag. Each commit is also what we PR upstream, so keep them independent. |

Preview/trivy changes ride along in the Coder build via `go.mod` replaces on the
patch branch (pointing at `altana-ai/preview` and `altana-ai/trivy`, which follow
the same `main`-pristine + patch-branch model). Those repos do **not** need their
own release workflow.

## Naming

Tags are `v<upstream version>-altana.<n>`: `v2.35.7-altana.1` is the first Altana build on
upstream v2.35.7, and `n` goes up by one on every rebuild of that base, whatever changed. The
tag does not name patches. The release notes list them, generated from the branch's commits
since the upstream tag. Never bump the upstream patch number, since that would collide with
Coder's own releases.

Releases before 2026-09-28 used `v<version>-param-closure[-customoauth][.n]` and
`patch/param-closure[-customoauth]-v<version>` branches. They stay published for rollback.

## Cutting a release

The workflow is version-agnostic. One branch (`release-ci`), one workflow, N
releases, driven entirely by inputs.

1. Create the patch branch from the upstream tag and apply the change:
   ```
   git fetch upstream                       # upstream = https://github.com/coder/coder.git
   git checkout v2.35.7 -b patch/altana-v2.35.7
   # apply each patch as its own commit
   git commit -am "fix(<area>): <what the patch does>"
   git push origin patch/altana-v2.35.7
   ```
2. Dispatch the build. `--ref` is the branch the *workflow definition* runs from
   (always `release-ci`); `-f ref` is the branch it **checks out and builds**;
   `-f tag` is the release it publishes:
   ```
   gh workflow run build-release.yml --repo altana-ai/coder --ref release-ci \
     -f ref=patch/altana-v2.35.7 \
     -f tag=v2.35.7-altana.1
   ```
3. The workflow builds `linux/arm64` and `linux/amd64`, and publishes a release
   whose assets match the existing convention: a bare binary
   `coder_<tag>_linux_<arch>` plus a `.sha256`.

The client CLI and agent binaries the server serves at `/bin` are **not** built
from the patch branch: the workflow downloads upstream's signed slim binaries
for the tag's base version (`v2.35.7-altana.2` → `2.35.7`) from
`releases.coder.com`, verifies each with `gpgv` against Coder's release key
(`.github/coder-release-signing-key.asc`, fingerprint pinned in the workflow),
and embeds them with their `.asc` signatures. The VS Code/Cursor extension
verifies the CLI it downloads against that key, so a binary we compile always
fails with "Signed digest did not match". This only works while every patch is
server-side; patching CLI, agent, or SSH code would bring the warning back.

Coder Desktop also runs the CLI it downloads and refuses the server unless
`/api/v2/buildinfo` reports the same version. The workflow stamps the embedded
CLI's version into the server with `build_go.sh --client-version`, so
`version` there matches it, and `server_version` (and `coder version` on the
server) keeps the `-altana.<n>` tag.

Dev and prod can be on different versions: keep one `patch/altana-v<version>` branch per
base, apply a new patch to each, and dispatch once each (e.g. `v2.36.4-altana.1` for dev,
`v2.35.7-altana.1` for prod). `release-ci` never changes between versions.

## CI

Upstream's `.github/workflows/ci.yaml` picks large Depot runners only when the repo owner is
`coder`. On this fork every job falls back to small GitHub-hosted runners and the PR result is
red whatever the patch does. The fork disables `ci.yaml` (a repo setting keyed by the file path,
so no upstream file changes and every sync keeps it) and runs its own PR checks instead:

- `altana-ci.yaml`: the entry point on `pull_request`. On `release-ci` it calls the jobs file
  locally. Each patch branch carries a copy that calls
  `altana-ai/coder/.github/workflows/altana-ci-jobs.yaml@release-ci`, because GitHub reads a PR's
  workflows from the PR's own commit, never from the default branch.
- `altana-ci-jobs.yaml`: the checks, all on `ubuntu-latest`, which is free for a public repo.

| Check | Runs when | What it covers |
| --- | --- | --- |
| `test-go` | Go files change, PR not into `release-ci` | `make test` on the touched packages only, against Postgres, 45-minute Go timeout |
| `gen` | Any file outside `.github/`, `.claude/`, `docs/` and `*.md` changes | `make gen` with a 30-minute limit, then no unstaged files |
| `fmt` | Same as `gen` | `make fmt`, then no unstaged files |
| `lint` | Same as `gen` | typos and `make lint`, which includes golangci-lint on every package |
| `actionlint` | A workflow file changes | Every workflow under `.github/workflows/` |
| `required` | Always | Passes only if every job above passed or was skipped; a failed or cancelled job fails it |

`gen`, `fmt` and `lint` drop `docs/altana/` and `.claude/CLAUDE.md` first, since those fork-only
files do not follow upstream's docs rules.

What CI does not cover, so the PR's own proof must: tests of packages that import the touched
ones (`lint` still type-checks them), Windows, macOS, Postgres 17, the race detector, Storybook
and the site's unit tests, and how the patch behaves on a running server (dev first).

Repo settings an admin applies once (kept out of the files so upstream syncs stay clean):

1. `gh workflow disable ci.yaml --repo altana-ai/coder`, so upstream's checks stop reporting red.
2. Optional: `gh workflow disable contrib.yaml` and `pr-auto-assign.yaml`. GitHub blocks
   `pull_request_target` on public repos, so they only fail at startup.
3. Optional: require the `altana / required` check in the `release-ci` and `patch/altana-v*` ruleset.

A new upstream workflow that runs on `pull_request` and goes red here needs the same
`gh workflow disable`.

## How the monorepo consumes a release

`apps/terraform/applications/coder/.../install-coder.sh` (and the workspace-proxy
equivalent) fetch the binary from this fork's releases; the environment's
`coder_version` in tfvars selects the tag (e.g. `2.35.7-altana.1`), and
`coder_provisioner_binary_sha256` pins the arm64 asset's published `.sha256`.

## Pulling in new upstream versions

`main` is a pristine mirror, so it always fast-forwards:

```
git fetch upstream
git checkout main && git merge --ff-only upstream/main && git push origin main
```
(or the GitHub "Sync fork" button.)

`release-ci` has diverged by exactly one isolated file, so it never
fast-forwards, but merging `main` into it is always conflict-free:

```
git checkout release-ci && git merge main && git push origin release-ci
```

`release-ci` rarely needs this: the workflow builds whatever `ref` you pass, not
`release-ci` itself, so it can sit still across upstream releases.

To move to a newer upstream version, cut a fresh branch from the new tag and cherry-pick
the patches upstream has not merged yet, then start that base at `-altana.1`:

```
git checkout v2.37.0 -b patch/altana-v2.37.0
git cherry-pick <the CI caller commit> <patch commits still needed>
```

Carry the CI caller commit first, so PRs into the new branch get the fork checks. It
adds a file upstream never has, so it always applies cleanly, and the release notes
leave it out.

Because `main` is never polluted and patches are tag-based, upstream rebasing is
never blocked by anything we carry.
