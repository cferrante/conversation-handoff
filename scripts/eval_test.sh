#!/usr/bin/env bash
# Tests for make eval against a fake model: criterion 5 of step 004, and that it writes results
# only for a model that is there. It never touches docs/evaluation.md.
set -u
cd "$(dirname "$0")/.." || exit 1
# A model chosen in the caller's shell has no part in these tests.
unset MODEL_URL MODEL_NAME MODEL_API_KEY
fails=0
tmp=$(mktemp -d)
out=$tmp/out
export EVAL_RESULTS=$tmp/evaluation.md
fake=""
trap '[ -z "$fake" ] || kill "$fake" 2>/dev/null; rm -rf "$tmp"' EXIT

fail() {
	echo "FAIL $1"
	sed 's/^/    /' "$out" | tail -n 20
	fails=$((fails + 1))
}
expect() { # name, text the last run must have printed
	grep -qF -- "$2" "$out" || fail "$1: output lacks: $2"
}

port=""
for _ in $(seq 50); do
	p=$((20000 + RANDOM % 10000))
	[ "$(scripts/port-state "$p")" = free ] && port=$p && break
done
[ -n "$port" ] || {
	echo "FAIL no free port found"
	exit 1
}
go build -o "$tmp/fakemodel" ./cmd/fakemodel || exit 1
FAKE_MODEL_PORT=$port "$tmp/fakemodel" >"$tmp/fake.log" 2>&1 &
fake=$!
for _ in $(seq 50); do
	[ "$(scripts/port-state "$port")" = free ] || break
	sleep 0.1
done
model="http://127.0.0.1:$port/v1"

# 1. What can't be evaluated stops, says why, and leaves the results as they were.
echo "earlier results" >"$EVAL_RESULTS"
stops() { # name, text it must print, then the settings
	local name=$1 text=$2 was
	shift 2
	was=$(cat "$EVAL_RESULTS")
	if env "$@" make --no-print-directory eval >"$out" 2>&1; then fail "$name: exited 0"; fi
	expect "$name" "$text"
	[ "$(cat "$EVAL_RESULTS")" = "$was" ] || fail "$name: the results file changed"
}
stops "no model" "MODEL_URL and MODEL_NAME are not set" A=1
stops "half a choice" "MODEL_NAME is not set" MODEL_URL="$model"
stops "a missing model" "ollama pull no-such-model" MODEL_URL="$model" MODEL_NAME=no-such-model
rm "$EVAL_RESULTS"

# 2. Fake models that are there are scored, each in its own section. One hands everything off, so
# it misses exactly the covered cases; one answers everything, so it passes none that need a person.
for name in fake-handoff fake-invents; do
	MODEL_URL="$model" MODEL_NAME=$name make --no-print-directory eval >"$out" 2>&1 || fail "$name: exited non-zero"
	expect "$name" "$name doesn't meet the bar"
	grep -qF "## \`$name\`" "$EVAL_RESULTS" || fail "$name: has no section in the results"
done
# 3. The held-out cases are scored under their own heading, beside the model's other results.
MODEL_URL="$model" MODEL_NAME=fake-handoff EVAL_CASES=heldout make --no-print-directory eval >"$out" 2>&1 || fail "held out: exited non-zero"
expect "held out" "6 of 10 cases passed"
stops "unknown cases" "EVAL_CASES is nope" MODEL_URL="$model" MODEL_NAME=fake-handoff EVAL_CASES=nope
cp "$EVAL_RESULTS" "$out"
expect "held out" "## \`fake-handoff, held-out\`"
expect "held out" "| 6 of 10 | No |"
expect "fake-handoff" "| 18 of 28 | No |"
expect "fake-invents" "| needs a person | 0 of 5 | 5 |"

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   make eval"
