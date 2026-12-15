#!/usr/bin/env bash
# Tests for scripts/run (make run), criterion 8 of step 001: it names a missing prerequisite
# and its fix, and with everything in place it plays the sample conversation.
set -u
cd "$(dirname "$0")/.." || exit 1
fails=0
out=$(mktemp)
trap 'rm -f "$out"' EXIT

fail() {
	echo "FAIL $1"
	sed 's/^/    /' "$out" | tail -n 20
	fails=$((fails + 1))
}

expect() { # name, pattern: the last run's output must contain pattern
	grep -qF -- "$2" "$out" || fail "$1: output lacks: $2"
}

# A free TCP port on 127.0.0.1, so the test never collides with a running service.
free_port() {
	local p
	for _ in $(seq 50); do
		p=$((20000 + RANDOM % 20000))
		ss -ltn | grep -q ":$p\b" || {
			echo "$p"
			return
		}
	done
	return 1
}

# 1. Go missing: GO names the Go command; a path that doesn't exist stands for no Go.
if GO=/nonexistent/go scripts/run >"$out" 2>&1; then
	fail "no Go: exited 0"
else
	expect "no Go" "Go is not installed"
	expect "no Go" "make setup"
fi

# 2. Postgres unreachable: the libpq setting PGHOST points at a socket folder with no server.
if PGHOST=/nonexistent scripts/run >"$out" 2>&1; then
	fail "no Postgres: exited 0"
else
	expect "no Postgres" "can't reach PostgreSQL"
	expect "no Postgres" "sudo service postgresql start"
fi

# 3. Everything in place: a throwaway database and free ports.
db="run_test_$$_$RANDOM"
createdb "$db" || {
	echo "FAIL could not create a test database (needs a Postgres role with CREATEDB)"
	exit 1
}
if ! api_port=$(free_port) || ! provider_port=$(free_port); then
	echo "FAIL no free port found"
	exit 1
fi
if DATABASE_URL="dbname=$db" API_PORT="$api_port" FAKE_PROVIDER_PORT="$provider_port" \
	scripts/run >"$out" 2>&1; then
	expect "full run" "dropped: this message is already saved"
	expect "full run" "the AI's reply, sent once"
	expect "full run" "the conversation is now waiting"
	expect "full run" 'The provider sent 1 message in all, and nothing after "agent".'
	if ss -ltn | grep -qE ":($api_port|$provider_port)\b"; then
		fail "full run: a service is still listening after the run"
	fi
else
	fail "full run: exited non-zero"
fi
dropdb --force "$db" || echo "warning: could not drop test database $db"

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   scripts/run"
