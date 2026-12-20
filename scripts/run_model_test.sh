#!/usr/bin/env bash
# Tests for scripts/run (make run) with and without a model, against a fake one: criteria 2, 3,
# 4 and 6 of step 004, and 7 for what it prints.
set -u
cd "$(dirname "$0")/.." || exit 1
# A model chosen in the caller's shell has no part in these tests.
unset MODEL_URL MODEL_NAME MODEL_API_KEY
fails=0
tmp=$(mktemp -d)
out=$tmp/out
db="run_model_test_$$_$RANDOM"
fake=""
trap '[ -z "$fake" ] || kill "$fake" 2>/dev/null; dropdb --force --if-exists "$db" 2>/dev/null; rm -rf "$tmp"' EXIT

fail() {
	echo "FAIL $1"
	sed 's/^/    /' "$out" | tail -n 30
	fails=$((fails + 1))
}
expect() { # name, text the last run must have printed
	grep -qF -- "$2" "$out" || fail "$1: output lacks: $2"
}
refuse() { # name, text the last run must not have printed
	! grep -qF -- "$2" "$out" || fail "$1: output holds: $2"
}

# Ports on 127.0.0.1 that are free and differ. The range is below the ports Linux and macOS give
# to outgoing connections.
ports=()
for _ in $(seq 80); do
	p=$((20000 + RANDOM % 10000))
	[ "$(scripts/port-state "$p")" = free ] && [[ " ${ports[*]-} " != *" $p "* ]] && ports+=("$p")
	[ "${#ports[@]}" -lt 4 ] || break
done
[ "${#ports[@]}" -eq 4 ] || {
	echo "FAIL no free ports found"
	exit 1
}
createdb "$db" || {
	echo "FAIL could not create a test database (needs a Postgres role with CREATEDB)"
	exit 1
}
export DATABASE_URL="dbname=$db" API_PORT=${ports[0]} FAKE_PROVIDER_PORT=${ports[1]}
model="http://127.0.0.1:${ports[2]}/v1"
nothing="http://127.0.0.1:${ports[3]}/v1"

go build -o "$tmp/fakemodel" ./cmd/fakemodel || exit 1
FAKE_MODEL_PORT=${ports[2]} "$tmp/fakemodel" >"$tmp/fake.log" 2>&1 &
fake=$!
for _ in $(seq 50); do
	[ "$(scripts/port-state "${ports[2]}")" = free ] || break
	sleep 0.1
done

# 1. No model: it says what the replies are, and how to turn a real one on.
scripts/run >"$out" 2>&1 || fail "no model: exited non-zero"
expect "no model" "a stub, not a model"
expect "no model" "MODEL_URL and MODEL_NAME choose a model"
expect "no model" "a stub's reply, sent once"
refuse "no model" "A third customer"

# 2. A choice that can't work: it stops before any service starts, and names the fix.
stops() { # name, then the settings to run with
	local name=$1
	shift
	if env "$@" scripts/run >"$out" 2>&1; then fail "$name: exited 0"; fi
	refuse "$name" "make run: starting"
}
stops "only the address" MODEL_URL="$model"
expect "only the address" "MODEL_NAME is not set"
stops "only the name" MODEL_NAME=fake-model
expect "only the name" "MODEL_URL is not set"
stops "nothing there" MODEL_URL="$nothing" MODEL_NAME=fake-model
expect "nothing there" "nothing answers at $nothing"
expect "nothing there" "ollama serve"
stops "a missing model" MODEL_URL="$model" MODEL_NAME=no-such-model
expect "a missing model" "ollama pull no-such-model"

# 3. A model that is ready: it is named beside its replies, and what it can't answer is seen to
# go to a person. The key, new each run, is printed nowhere.
MODEL_API_KEY=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
export MODEL_API_KEY
MODEL_URL="$model" MODEL_NAME=fake-model scripts/run >"$out" 2>&1 || fail "a model: exited non-zero"
expect "a model" "the model fake-model at $model"
expect "a model" "the reply of the model fake-model, sent once"
expect "a model" "              Helpful bot. Need a human? Text AGENT."
expect "a model" "A third customer"
expect "a model" "handed to a person: the model fake-model had no answer in the brand's facts"
expect "a model" "The provider sent 1 message in all"
refuse "a model" "a stub"
refuse "a model" "$MODEL_API_KEY"

# 4. A model that hands off the first question too: the output says so, and the run isn't a failure.
MODEL_URL="$model" MODEL_NAME=fake-handoff scripts/run >"$out" 2>&1 || fail "a model that hands off: exited non-zero"
expect "a model that hands off" "handed to a person: the model fake-handoff had no answer in the brand's facts"
expect "a model that hands off" "The provider sent 0 messages in all"

# 5. A model that answers what the facts don't cover: the output doesn't present that as right.
MODEL_URL="$model" MODEL_NAME=fake-invents scripts/run >"$out" 2>&1 || fail "a model that invents: exited non-zero"
expect "a model that invents" "answered, though the brand's facts don't say: it should have handed off"
expect "a model that invents" "The provider sent 2 messages in all"

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   scripts/run with a model"
