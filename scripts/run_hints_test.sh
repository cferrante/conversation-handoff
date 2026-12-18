#!/usr/bin/env bash
# Tests for the hints scripts/run (make run) gives when Postgres isn't ready, criterion 3 of
# step 002: each names the command that fixes it on the system it runs on. Stand-in commands
# take the place of uname and, where needed, Postgres's own, so both systems' hints are tested
# on either system.
set -u
cd "$(dirname "$0")/.." || exit 1
fails=0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
me=$(id -un)

stand_in() { # folder, command, shell body
	mkdir -p "$tmp/$1"
	printf '#!/bin/sh\n%s\n' "$3" >"$tmp/$1/$2"
	chmod +x "$tmp/$1/$2"
}
stand_in Linux uname 'echo Linux'
stand_in Darwin uname 'echo Darwin'

# Every command the script needs to get as far as looking for Postgres, and none of Postgres's.
mkdir "$tmp/no-postgres"
for c in bash dirname id; do ln -s "$(command -v "$c")" "$tmp/no-postgres/$c"; done

# A server that answers, with no conversation_handoff database, for a role that can't create one.
stand_in no-createdb pg_isready 'exit 0'
stand_in no-createdb psql 'echo 0'
stand_in no-createdb createdb 'exit 1'

hint() { # name, system, wanted problem, wanted command, then the settings to run with
	local name="$1, on $2" system=$2 problem=$3 command=$4 out
	shift 4
	if out=$(env -u DATABASE_URL GO=true "$@" scripts/run 2>&1); then
		echo "FAIL $name: exited 0"
		fails=$((fails + 1))
	fi
	for wanted in "$problem" "$command"; do
		[[ $out == *"$wanted"* ]] || {
			echo "FAIL $name: lacks: $wanted; it said: $out"
			fails=$((fails + 1))
		}
	done
	if [ "$system" = Darwin ]; then
		for wrong in 'apt ' 'sudo' 'service postgresql' '-u postgres'; do
			[[ $out != *"$wrong"* ]] || {
				echo "FAIL $name: gives a Linux command ($wrong): $out"
				fails=$((fails + 1))
			}
		done
	elif [[ $out == *brew* ]]; then
		echo "FAIL $name: gives a Mac command: $out"
		fails=$((fails + 1))
	fi
}

# Not installed.
p="PostgreSQL is not installed"
hint "not installed" Linux "$p" "sudo apt install postgresql, then: sudo -u postgres createuser --createdb \"\$USER\"" \
	PATH="$tmp/Linux:$tmp/no-postgres"
hint "not installed" Darwin "$p" "brew install postgresql@18, then: export PATH=\"\$(brew --prefix)/opt/postgresql@18/bin:\$PATH\"" \
	PATH="$tmp/Darwin:$tmp/no-postgres"

# Not running: PGHOST points at a socket folder with no server.
p="can't reach PostgreSQL"
hint "not running" Linux "$p" "sudo service postgresql start" PATH="$tmp/Linux:$PATH" PGHOST=/nonexistent
hint "not running" Darwin "$p" "brew services start postgresql@18" PATH="$tmp/Darwin:$PATH" PGHOST=/nonexistent

# Running, with no role for this account: PGUSER names a role that doesn't exist.
p="PostgreSQL is running but won't let $me in"
hint "no role" Linux "$p" "sudo -u postgres createuser --createdb \"\$USER\"" \
	PATH="$tmp/Linux:$PATH" PGUSER="no_such_role_$$"
hint "no role" Darwin "$p" "from the Mac account that installed PostgreSQL: createuser --createdb \"$me\"" \
	PATH="$tmp/Darwin:$PATH" PGUSER="no_such_role_$$"

# A role that can't create databases.
p="the role needs CREATEDB"
hint "no CREATEDB" Linux "$p" "sudo -u postgres psql -c 'alter role \"$me\" createdb'" \
	PATH="$tmp/Linux:$tmp/no-createdb:$PATH"
hint "no CREATEDB" Darwin "$p" "from the Mac account that installed PostgreSQL: psql -d postgres -c 'alter role \"$me\" createdb'" \
	PATH="$tmp/Darwin:$tmp/no-createdb:$PATH"

if [ "$fails" -ne 0 ]; then
	exit 1
fi
echo "ok   scripts/run hints"
