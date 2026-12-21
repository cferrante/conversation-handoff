# Contributing

## Getting started

1. On a Mac with an Apple chip, first `brew install make bash jq` and put them ahead of the
   older ones macOS ships:
   `export PATH="$(brew --prefix)/opt/make/libexec/gnubin:$(brew --prefix)/bin:$PATH"`. `make`
   refuses to run with those.
2. Install [mise](https://mise.jdx.dev) (`curl -fsSL https://mise.run | sh`), clone the
   repo, then run `make setup`. It installs the tools `mise.toml` pins, from the downloads and
   checksums in `mise.lock`; make's targets run those versions. To add or upgrade a tool,
   change `mise.toml`, then run `mise lock --platform linux-x64,macos-arm64` and commit both
   files.
3. Run `make verify`. It should end with "verify: all checks passed".

## How a change is made

1. **Spec, then plan.** [docs/roadmap.md](docs/roadmap.md) lists the milestones, every step
   and at most two next ones. A step starts as a folder in `docs/steps/`, copied from
   `docs/steps/000-template/` and listed in the roadmap, whose `spec.md` (outcome, scope, acceptance criteria, what
   happens when it goes wrong, constraints, decisions) is agreed before
   anything else, then its `plan.md`, which is shown before the first commit. Every plan has
   one shape: a header line (Milestone · Step · Status, the status matching the roadmap
   row); `## Approach` and `## Known pitfalls, handled up front`, tables of how each part is
   built and which row handles each risk; `## Work`, a table of ID (`NNN.N`, cited by
   commits, deviations and findings) | Work | Test that must fail first | Done when |
   Status; `## Evidence`, one line per check (ID | Check | Result), each check named
   Failed first, Passed first time, Passes, Break: *what was broken*, or Measured;
   `## Deviations`; `## Review findings`. A status of ✅ counts as Done. Rows run in the
   order the work is done and are never renumbered. A gap found mid-step that is part of the step's outcome
   becomes a new row (and a criterion, once agreed), fixed in its own commit. "Done when"
   must be checkable before the merge; anything measurable only later goes in a decision
   record's update note.
   A step that builds nothing has a plan with its outcome and no spec. While a spec is a
   Draft, each point not yet settled is marked `[NEEDS CLARIFICATION]`; an Approved spec
   holds none.
2. **A branch and pull request per step.** Nothing is committed to `main` directly.
3. **Test first.** A new test is seen failing for the right reason before the code that
   makes it pass. A red run counts only when its own assertion fails: a panic, a build error or
   a timeout shows that something broke, not that the test checks the right thing, so a stub
   returns a well-formed wrong value. A test that passes on its first run is suspect: break the
   code on purpose to prove the test catches it. Such a break counts only once it builds.
4. **One logical change per commit,** each leaving `make verify-fast` green. The subject
   follows [Conventional Commits](https://www.conventionalcommits.org):
   `type(scope): description` or `type: description`, imperative, lower-case after the colon,
   at most 72 characters, with `!` before the colon for a breaking change ("feat(retry): add
   the retry limit"). The type is one of `feat`, `fix`, `docs`, `test`, `refactor`, `ci`,
   `chore` or `dev` (the developer tooling: tasks, hooks, local setup). Only git's own merge,
   revert, `fixup!`, `squash!` and `amend!` subjects take another form. The body says why.
   A check this repo adds (its own lint or tests) goes in `repo.mk` as a target listed in
   `REPO_CHECKS`, and a script to lint in `REPO_SHELL_FILES`, never in the `Makefile`, which
   holds only the common targets. A warning a script must keep is disabled in the script
   itself, with its reason, where review sees it.
5. **Review in a fresh context** at the end of each step, by someone or an agent that
   didn't write the change. Each finding is reproduced (or shown not to hold) before it is
   fixed, test-first, one commit per change, and gets an outcome in the step's plan: fixed
   (with the commit), skipped (with why) or no change needed (with why).
6. **Show how to try it.** A change anyone can run comes with numbered steps and the output
   each one shows, run exactly as written first; they go in the pull request's `## Testing`
   section, not in committed files.
7. **Close the step, then merge only green.** Before the merge, the step's roadmap row and
   spec are set to Done, and its milestone too if it was the last step, which also releases a
   version ([Changelog](#changelog)); the step's plan isn't edited after. CI runs `make setup verify` on every pull request. In a clone with
   no remote there is no pull request: with `make verify` green on the step's branch, it
   reaches `main` by fast-forward, `git switch main && git merge --ff-only <branch>`. A
   fast-forward adds no commit, so every commit on `main` was checked on its branch: `main`
   gets no merge commits, cherry-picks or reverts. A branch that has fallen behind is rebased
   first.

Anything not done as planned is recorded as a deviation in the step it belongs to.

## Changelog

[CHANGELOG.md](CHANGELOG.md) is for someone running the system, so it holds only what they
would notice, in their terms: one line an entry, with the pull request. Refactors, tests and
notes stay out.

- The pull request that makes a change adds its line under Unreleased.
- Closing a milestone releases a version: in the closing commit, the Unreleased entries move
  to a new section, `## [X.Y.Z] - YYYY-MM-DD`; once merged, that commit is tagged `vX.Y.Z`.
  Every version tag has a section.

## Files that gate a merge

CI (`.github/workflows/`) and the secret-scan config (`.gitleaks.toml`) decide what a change
must pass. A change to one comes with a test showing what it must block and what it must
still allow.

Rules that apply only to some files (a language, migrations) go in `.claude/rules/*.md`, each
with a `paths:` header, added with the first code they cover; list the folder in `AGENTS.md`
then.

## Decisions

[docs/decisions.md](docs/decisions.md) is the front page: the architecture diagram, the ten
decisions a new reader most needs, and an appendix linking every record.

- A choice between real options gets an architecture decision record (ADR) in
  `docs/decisions/` (from `000-template.md`), and a row in the appendix. Costs are measured or quoted from a dated
  source. A record that is replaced stays, marked "Superseded by NNN".
- A decision that changes gets a new record. One changed only in part stays accepted, with a
  dated note ("Updated YYYY-MM-DD: changed in part by NNN") linking the new record. Any other
  dated note only adds facts, such as a later measurement. Dated notes go oldest first, each
  below the one before.
- A milestone or next step names only the outcome it must reach, never the tool. Its records
  are written with its spec, so their costs are current, and the spec links them.
- A decision that adds a part or changes how data flows updates the diagram in the same commit.
- The tables must stay complete; review checks them, and whether the top ten and the diagram
  still hold.

## Data model

A repo with a database shows its tables on one page, `docs/data-model.md`, so a reader sees how
they link without reading every migration. A repo with no database has no such page.

- It is made in the same commit as the first migration, or with the next one if the database came
  first, and linked from `docs/decisions.md` (under the architecture diagram) and `AGENTS.md`.
- It holds an entity relationship diagram (ERD), a Mermaid `erDiagram`: each table with its
  columns, types and keys, a few words on a column whose name doesn't explain it, and how the
  tables link. Anything left out, such as a migration tool's own table, is named above it.
- It shows only what the migrations create. A planned table belongs in its step's spec.
- Every later migration changes the page in its own commit. The rules file for migrations, in
  `.claude/rules/`, says so too, and review compares the two.

## Writing for a public reader

The repo, its history and its pull requests are written to be read by anyone:

- Describe the system and its users by role ("a billing analyst").
- No personal names, home paths, machine names or emails, apart from GitHub noreply
  addresses in commit metadata. State a measured platform as a spec ("Ubuntu 26.04,
  x86-64, 8 cores").
- Every decision is written with this repo's own reasons and costs.
- No working notes: unanswered questions and drafts are kept outside the repo.

Review checks each of these.
