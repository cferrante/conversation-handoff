# This repo's gate: verify-fast before each commit; CI runs setup and verify. Each target
# prints what failed and exits non-zero.
SHELL := bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := verify
.PHONY: setup lint test-shell verify-fast verify

# The tools mise.toml pins (mise.lock holds their checksums) come first on PATH, so every recipe
# runs the pinned versions. make setup installs them.
export PATH := $(shell mise bin-paths 2>/dev/null | tr '\n' ':')$(PATH)

# Every recipe relies on .SHELLFLAGS to stop at a failing command. make before 3.82 ignores it, so
# a failed check would pass; its .FEATURES lacks oneshell, added in the same release. The scripts
# need bash 5. A Mac ships an older one of each, so refuse both here, before any target runs.
MAC_PATH := export PATH="$$(brew --prefix)/opt/make/libexec/gnubin:$$(brew --prefix)/bin:$$PATH"
ifeq ($(filter oneshell,$(.FEATURES)),)
$(error this make is too old to stop at a failing command; on a Mac: brew install make bash jq, then $(MAC_PATH))
endif
ifeq ($(filter-out 0 1 2 3 4,$(shell bash -c 'echo $$BASH_VERSINFO')),)
$(error bash 5 or newer is needed; on a Mac: brew install bash, then $(MAC_PATH))
endif

# A repo's own targets go in repo.mk, never in this file: add a check to verify-fast with
# REPO_CHECKS += <target>, and more scripts to lint with REPO_SHELL_FILES += <path>.
# repo.mk is included after the variables and before the rules, so a recipe it gives for
# lint or test-shell is replaced by the one below; lint finds the shell files in its
# recipe, so no variable repo.mk sets can shrink that list. Keep the include here. Recipes use
# only flags that both GNU and BSD tools have, so they also run on a Mac.
REPO_CHECKS :=
REPO_SHELL_FILES :=
-include repo.mk

setup:
	@for t in git make jq; do \
	  command -v $$t >/dev/null || { { [ "$$(uname)" = Darwin ] && how="brew install $$t" || how="sudo apt install $$t"; \
	    echo "setup: $$t is missing; install it: $$how" >&2; exit 1; }; }; done
	@command -v mise >/dev/null || { echo "setup: mise is missing; install it: curl -fsSL https://mise.run | sh (see https://mise.jdx.dev)" >&2; exit 1; }
	@tools=$$(mise ls --local --json | jq -r 'keys[]' | tr '\n' ' '); \
	  [ -n "$$tools" ] || { echo "setup: mise.toml pins no tools" >&2; exit 1; }; \
	  mise install --locked $$tools
	@echo "setup: done"

# Every file with a sh or bash shebang in these folders, then the repo's additions. Each search
# runs on its own line into a file, so one that breaks stops the recipe instead of leaving
# fewer files to lint.
lint:
	@d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; \
	  for f in scripts .claude/hooks .githooks; do if [ -d "$$f" ]; then find "$$f" -type f; fi; done > "$$d/all"; \
	  find . -maxdepth 1 -type f | sed 's|^\./||' >> "$$d/all"; \
	  sort "$$d/all" > "$$d/sorted"; files=""; \
	  while IFS= read -r f; do [ -r "$$f" ] || { echo "lint: can't read $$f" >&2; exit 1; }; \
	    l=""; IFS= read -r l < "$$f" || true; \
	    if [[ $$l =~ ^'#!'(.*[^[:alnum:]_])?(ba)?sh([^[:alnum:]_]|$$) ]]; then files="$$files $$f"; fi; \
	  done < "$$d/sorted"; \
	  files="$$files $(REPO_SHELL_FILES)"; [ -z "$${files// /}" ] || shellcheck -x $$files

# The repo's own *_test.sh files, each run even after one fails. As in lint, a search that breaks
# stops the recipe instead of leaving fewer tests to run.
# TEST_JOBS of them at once (default: one per core); each test's output is kept apart and a
# failing one's FAIL lines are shown, after all have run.
TEST_JOBS ?= $(shell nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 1)
test-shell:
	@d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; \
	  for f in .claude/hooks scripts; do if [ -d "$$f" ]; then find "$$f" -name '*_test.sh'; fi; done > "$$d/all"; \
	  find . -maxdepth 1 -name '*_test.sh' | sed 's|^\./||' >> "$$d/all"; sort "$$d/all" > "$$d/list"; \
	  [ -s "$$d/list" ] || exit 0; \
	  tr '\n' '\0' < "$$d/list" | xargs -0 -P "$(TEST_JOBS)" -I{} bash -c 'k=$${1//\//_}; if "./$$1" > "$$2/$$k.out" 2>&1; then echo "ok   $$1"; else touch "$$2/$$k.fail"; fi' _ {} "$$d"; \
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
