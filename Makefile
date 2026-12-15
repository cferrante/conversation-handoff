# This repo's gate: verify-fast before each commit; CI runs setup and verify. Each target
# prints what failed and exits non-zero.
SHELL := bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := verify
.PHONY: setup lint test-shell verify-fast verify

# The tools mise.toml pins (mise.lock holds their checksums) come first on PATH, so every recipe
# runs the pinned versions. make setup installs them.
export PATH := $(shell mise bin-paths 2>/dev/null | tr '\n' ':')$(PATH)

# A repo's own targets go in repo.mk, never in this file: add a check to verify-fast with
# REPO_CHECKS += <target>, and more scripts to lint with REPO_SHELL_FILES += <path>.
# repo.mk is included after the variables and before the rules, so a recipe it gives for
# lint or test-shell is replaced by the one below; lint finds the shell files in its
# recipe, so no variable repo.mk sets can shrink that list. Keep the include here.
REPO_CHECKS :=
REPO_SHELL_FILES :=
-include repo.mk

setup:
	@for t in git make jq; do \
	  command -v $$t >/dev/null || { echo "setup: $$t is missing; install it: sudo apt install $$t" >&2; exit 1; }; done
	@command -v mise >/dev/null || { echo "setup: mise is missing; install it: curl -fsSL https://mise.run | sh (see https://mise.jdx.dev)" >&2; exit 1; }
	@tools=$$(mise ls --local --json | jq -r 'keys[]' | tr '\n' ' '); \
	  [ -n "$$tools" ] || { echo "setup: mise.toml pins no tools" >&2; exit 1; }; \
	  mise install --locked $$tools
	@echo "setup: done"

# Every file with a sh or bash shebang in these folders, then the repo's additions.
lint:
	@files=$$({ find scripts .claude/hooks .githooks -type f; find . -maxdepth 1 -type f -printf '%P\n'; } 2>/dev/null | sort \
	  | while read -r f; do head -n1 "$$f" | grep -qE '^#!.*\b(ba)?sh\b' && echo "$$f"; done; true); \
	  files="$$files $(REPO_SHELL_FILES)"; [ -z "$${files// /}" ] || shellcheck -x $$files

# The repo's own *_test.sh files, each run even after one fails.
# TEST_JOBS of them at once (default: one per core); each test's output is kept apart and a
# failing one's FAIL lines are shown, after all have run.
TEST_JOBS ?= $(shell nproc 2>/dev/null || echo 1)
test-shell:
	@d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; \
	  { find .claude/hooks scripts -name '*_test.sh' 2>/dev/null || true; find . -maxdepth 1 -name '*_test.sh' -printf '%P\n'; } | sort > "$$d/list"; \
	  xargs -r -d '\n' -P "$(TEST_JOBS)" -I{} bash -c 'k=$${1//\//_}; if "./$$1" > "$$2/$$k.out" 2>&1; then echo "ok   $$1"; else touch "$$2/$$k.fail"; fi' _ {} "$$d" < "$$d/list"; \
	  fails=0; while IFS= read -r t; do k=$${t//\//_}; [ -e "$$d/$$k.fail" ] || continue; \
	    grep -E '^FAIL' "$$d/$$k.out" || tail -n 5 "$$d/$$k.out"; echo "FAIL $$t"; fails=$$((fails + 1)); \
	  done < "$$d/list"; [ "$$fails" -eq 0 ]

verify-fast: lint test-shell $(REPO_CHECKS)

verify: verify-fast
	@rc=0; gitleaks git --redact --no-banner --exit-code 99 --config .gitleaks.toml . >/dev/null 2>&1 || rc=$$?; \
	  case $$rc in 0) ;; \
	    99) echo "gitleaks: a credential is in the history; see: gitleaks git --redact ." >&2; exit 1 ;; \
	    *) echo "gitleaks could not run (exit $$rc); see: gitleaks git --redact ." >&2; exit 1 ;; esac
	@shopt -s nullglob; wf=(.github/workflows/*.yml .github/workflows/*.yaml); \
	  if [ "$${#wf[@]}" -gt 0 ]; then actionlint "$${wf[@]}"; fi
	@echo "verify: all checks passed"
