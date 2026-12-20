#!/usr/bin/env bash
# Tests for scripts/run (make run). Criterion 8 of step 001: it names a missing prerequisite
# and its fix, and with everything in place it plays the sample conversation. Criteria 1 and 2
# of step 002: it starts nothing when a port is in use or can't be checked.
set -u
cd "$(dirname "$0")/.." || exit 1
# A model chosen in the caller's shell has no part in these tests.
unset MODEL_URL MODEL_NAME MODEL_API_KEY
fails=0
out=$(mktemp)
listening=$(mktemp)
listener=""
trap '[ -z "$listener" ] || kill "$listener" 2>/dev/null; rm -f "$out" "$listening"' EXIT

fail() {
	echo "FAIL $1"
	sed 's/^/    /' "$out" | tail -n 20
	fails=$((fails + 1))
}

expect() { # name, pattern: the last run's output must contain pattern
	grep -qF -- "$2" "$out" || fail "$1: output lacks: $2"
}

expect_not_started() { # name: the last run must have stopped before building or starting
	! grep -qE 'building|starting' "$out" || fail "$1: it went on to build or start services"
}

# A free TCP port on 127.0.0.1, so the test never collides with a running service. The range is
# below the ports Linux and macOS give to outgoing connections.
free_port() {
	local p
	for _ in $(seq 50); do
		p=$((20000 + RANDOM % 10000))
		if [ "$(scripts/port-state "$p")" = free ]; then
			echo "$p"
			return
		fi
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
# run_hints_test.sh checks the command each system's hint gives.
if PGHOST=/nonexistent scripts/run >"$out" 2>&1; then
	fail "no Postgres: exited 0"
else
	expect "no Postgres" "can't reach PostgreSQL"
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
	expect "full run" "held for a person: it may be an opt-out, so the AI doesn't answer"
	expect "full run" 'The provider sent 1 message in all: nothing after "agent", and nothing to the second customer.'
	expect "full run" "make waiting"
	for port in "$api_port" "$provider_port"; do
		[ "$(scripts/port-state "$port")" = free ] ||
			fail "full run: port $port isn't free after the run"
	done
	# Step 003, criterion 19: both sample customers are then in the list, with their reasons.
	if DATABASE_URL="dbname=$db" make --no-print-directory waiting >"$out" 2>&1; then
		expect "make waiting" "2 conversations wait for a person"
		expect "make waiting" 'asked for a person: "agent"'
		expect "make waiting" 'may be an opt-out: "please stop texting me"'
	else
		fail "make waiting: exited non-zero"
	fi
else
	fail "full run: exited non-zero"
fi

# 4. A port in use, for each service: it stops and names the port and its setting.
perl -MIO::Socket::INET -e '$| = 1;
	$s = IO::Socket::INET->new(LocalAddr => "127.0.0.1", LocalPort => 0, Listen => 5) or die;
	print $s->sockport, "\n"; sleep 120' >"$listening" &
listener=$!
for _ in $(seq 100); do
	[ -s "$listening" ] && break
	sleep 0.1
done
busy=$(cat "$listening")
[ -n "$busy" ] || fail "port in use: the test's listener did not start"
for setting in API_PORT FAKE_PROVIDER_PORT; do
	if env DATABASE_URL="dbname=$db" API_PORT="$api_port" FAKE_PROVIDER_PORT="$provider_port" \
		"$setting=$busy" scripts/run >"$out" 2>&1; then
		fail "port in use: exited 0"
	fi
	expect "port in use" "port $busy is in use; choose another with $setting=<port> make run"
	expect_not_started "port in use"
done

# 5. A port that can't be checked, for each service: it stops and never takes it as free.
for setting in API_PORT FAKE_PROVIDER_PORT; do
	if env DATABASE_URL="dbname=$db" API_PORT="$api_port" FAKE_PROVIDER_PORT="$provider_port" \
		"$setting=99999" scripts/run >"$out" 2>&1; then
		fail "port not checked: exited 0"
	fi
	expect "port not checked" "couldn't check port 99999, set by $setting"
	expect_not_started "port not checked"
done

# 6. The same port for both services: it stops and names both settings.
if env DATABASE_URL="dbname=$db" API_PORT="$api_port" FAKE_PROVIDER_PORT="$api_port" \
	scripts/run >"$out" 2>&1; then
	fail "same port twice: exited 0"
fi
expect "same port twice" "API_PORT and FAKE_PROVIDER_PORT are both $api_port; give each its own port"
expect_not_started "same port twice"
dropdb --force "$db" || echo "warning: could not drop test database $db"

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   scripts/run"
