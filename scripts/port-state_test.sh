#!/usr/bin/env bash
# Tests for scripts/port-state, criteria 1 and 2 of step 002: a port in use is never reported
# as free, and neither is one that can't be checked.
set -u
cd "$(dirname "$0")/.." || exit 1
fails=0
tmp=$(mktemp -d)
listener=""
trap '[ -z "$listener" ] || kill "$listener" 2>/dev/null; rm -rf "$tmp"' EXIT

expect() { # name, port, wanted exit code, wanted standard output
	local got code=0
	got=$(scripts/port-state "$2" 2>"$tmp/err") || code=$?
	if [ "$code" -ne "$3" ] || [ "$got" != "$4" ]; then
		echo "FAIL $1: port '$2' gave \"$got\", exit $code; want \"$4\", exit $3"
		fails=$((fails + 1))
	fi
}

# A listener on a port the system picks, so the test never collides with a running service.
# Perl is on both Linux and macOS.
perl -MIO::Socket::INET -e '$| = 1;
	$s = IO::Socket::INET->new(LocalAddr => "127.0.0.1", LocalPort => 0, Listen => 5) or die;
	print $s->sockport, "\n"; sleep 60' >"$tmp/port" &
listener=$!
for _ in $(seq 100); do
	[ -s "$tmp/port" ] && break
	sleep 0.1
done
port=$(cat "$tmp/port")
[ -n "$port" ] || {
	echo "FAIL the test's listener did not start"
	exit 1
}

expect "a listening port" "$port" 0 "in use"

# A connection that fails for another reason than "refused" says nothing about the port. Bash
# reads BASH_ENV before the script, so the stand-in exec there fails as a broken network would,
# while the port is in use.
echo 'exec() { echo "Network is unreachable" >&2; return 1; }' >"$tmp/broken-network"
BASH_ENV="$tmp/broken-network" expect "a check that can't connect" "$port" 2 ""
grep -qF "couldn't check port '$port': Network is unreachable" "$tmp/err" || {
	echo "FAIL a check that can't connect gave another reason: $(cat "$tmp/err")"
	fails=$((fails + 1))
}

kill "$listener"
wait "$listener" 2>/dev/null
listener=""
expect "the same port, closed" "$port" 0 "free"

# Bash wraps a number above 65535 to another port, so it must be refused before connecting.
for bad in 99999 65536 0 -1 abc "" "80 81"; do
	expect "not a port" "$bad" 2 ""
	grep -qF "couldn't check" "$tmp/err" || {
		echo "FAIL not a port: '$bad' gave no reason"
		fails=$((fails + 1))
	}
done

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   scripts/port-state"
