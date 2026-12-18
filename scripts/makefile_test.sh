#!/usr/bin/env bash
# Tests for the Makefile, criterion 5 of step 002 and what lint and test-shell must never let
# pass, in throwaway folders that hold only the Makefile and a few small scripts.
set -u
cd "$(dirname "$0")/.." || exit 1
top=$PWD
fails=0
tmp=$(mktemp -d)
trap 'chmod 700 "$tmp"/*/scripts/closed 2>/dev/null; rm -rf "$tmp"' EXIT
# This test may itself be run by make; the runs below must not inherit its settings.
unset MAKEFLAGS MFLAGS MAKELEVEL
# The pinned tools, so it also works when run on its own.
PATH="$(mise bin-paths 2>/dev/null | tr '\n' ':')$PATH"
make=$(command -v make)

new() { # a folder holding the Makefile and one passing test
	d=$(mktemp -d "$tmp/XXXXXX")
	mkdir "$d/scripts" "$d/stand-in"
	cp "$top/Makefile" "$d/"
	script scripts/ok_test.sh 'echo "ok   it"'
}
script() { # path, body
	printf '#!/usr/bin/env bash\n%s\n' "$2" >"$d/$1"
	chmod +x "$d/$1"
}
expect() { # name, pass or fail, text the output must hold, then the PATH and make's arguments
	local name=$1 want=$2 text=$3 path=$4 out got=pass
	shift 4
	out=$(cd "$d" && PATH="$path" "$make" "$@" 2>&1) || got=fail
	if [ "$got" != "$want" ] || [[ $out != *"$text"* ]]; then
		echo "FAIL $name: make $* should $want with \"$text\"; it did $got: $out"
		fails=$((fails + 1))
	fi
}

# The old make and bash that macOS ships are refused by every target. The stand-in bash changes
# only the answer about its version.
new
# shellcheck disable=SC2016 # the stand-in expands these when it runs
printf '#!/bin/sh\ncase "$*" in *BASH_VERSINFO*) echo 3 ;; *) exec "%s" "$@" ;; esac\n' "$(command -v bash)" >"$d/stand-in/bash"
chmod +x "$d/stand-in/bash"
for target in setup lint test-shell verify-fast verify; do
	expect "an old bash" fail "bash 5 or newer is needed; on a Mac: brew install bash" "$d/stand-in:$PATH" "$target"
	expect "an old make" fail "this make is too old to stop at a failing command; on a Mac: brew install make bash jq" "$PATH" .FEATURES= "$target"
done
expect "this make and bash" pass "ok   scripts/ok_test.sh" "$PATH" test-shell

# A missing tool's hint names the system's own installer.
for system in "Linux:sudo apt install jq" "Darwin:brew install jq"; do
	new
	for c in bash sh make git tr; do ln -s "$(command -v "$c")" "$d/stand-in/$c"; done
	printf '#!/bin/sh\necho %s\n' "${system%%:*}" >"$d/stand-in/uname"
	chmod +x "$d/stand-in/uname"
	expect "no jq on ${system%%:*}" fail "jq is missing; install it: ${system#*:}" "$d/stand-in" setup
done

# lint reads every script, or fails.
new
# shellcheck disable=SC2016 # an unquoted variable, for shellcheck to find
script scripts/bad 'echo $1'
expect "a bad script" fail "SC2086" "$PATH" lint
new
: >"$d/scripts/empty"
printf 'no final newline' >"$d/scripts/no-newline"
expect "an empty file and one with no final newline" pass "" "$PATH" lint

# test-shell runs every test, or fails.
new
script scripts/broken_test.sh 'echo "FAIL on purpose"; exit 1'
expect "a failing test" fail "FAIL scripts/broken_test.sh" "$PATH" test-shell
new
rm -r "$d/scripts"
expect "no tests at all" pass "" "$PATH" test-shell

# Root can read everything, so these two can't be set up as root.
if [ "$(id -u)" -ne 0 ]; then
	new
	script scripts/unreadable 'echo hi'
	chmod 000 "$d/scripts/unreadable"
	expect "a script lint can't read" fail "can't read scripts/unreadable" "$PATH" lint
	new
	mkdir "$d/scripts/closed"
	script scripts/closed/broken_test.sh 'exit 1'
	chmod 000 "$d/scripts/closed"
	expect "a folder test-shell can't search" fail "scripts/closed" "$PATH" test-shell
fi

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   Makefile"
