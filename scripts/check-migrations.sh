#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (C) 2026 Ujj Norbert

# A migration that ran is never edited, renamed or deleted; a change to the
# schema is a new migration (CLAUDE.md rule 6, migrations/RULES.md DB-01).
#
#   scripts/check-migrations.sh [BASE]
#
# Compares migrations/*.sql of the working tree (uncommitted changes
# included) with BASE, a commit that is already deployed or merged: by
# default the merge base with origin/main. It fails when a migration of
# BASE changed or disappeared, when a new migration's number is not above
# every number of BASE (it would run out of order on a server that has
# BASE), and when two migrations share a number.
set -eu

cd "$(git rev-parse --show-toplevel)"

base=${1:-}
if [ -z "$base" ]; then
  base=$(git merge-base HEAD origin/main 2>/dev/null || true)
fi
if [ -z "$base" ] || ! git cat-file -e "$base^{commit}" 2>/dev/null; then
  echo "check-migrations: no base commit to compare with (${1:-origin/main}); skipped" >&2
  exit 0
fi

fails=0
fail() {
  echo "check-migrations: $*" >&2
  fails=$((fails + 1))
}

# The number of a migration file without its leading zeros ("" if it has none).
num() { basename "$1" | sed -n 's/^\([0-9][0-9]*\)_.*/\1/p' | sed 's/^0*\([0-9]\)/\1/'; }

# The highest number BASE has.
top=0
for f in $(git ls-tree --name-only "$base" migrations/ | grep '\.sql$' || true); do
  n=$(num "$f")
  [ -n "$n" ] || continue
  [ "$n" -gt "$top" ] && top=$n
done

# Fixed in place (DB-01 exception): a migration that could not run on real
# data, fixed so that it does; a database where it ran is unaffected. Each
# one is named here with its reason, and in migrations/RULES.md.
#   00078: the backfill's untitled session names collided (UUIDv7 prefix).
fixed=" migrations/00078_sessions.sql "

# Changed or removed migrations of BASE (renames count as both).
git diff --no-renames --name-status "$base" -- 'migrations/*.sql' >"${TMPDIR:-/tmp}/check-migrations.$$" || true
while IFS="$(printf '\t')" read -r status file; do
  [ -n "$status" ] || continue
  case "$status" in
    A) ;;
    D) fail "$file ran already and was deleted; never remove a migration" ;;
    M) case "$fixed" in
         *" $file "*) ;;
         *) fail "$file ran already and was changed ($status); write a new migration instead" ;;
       esac ;;
    *) fail "$file ran already and was changed ($status); write a new migration instead" ;;
  esac
done <"${TMPDIR:-/tmp}/check-migrations.$$"
rm -f "${TMPDIR:-/tmp}/check-migrations.$$"

# New migrations (committed or not): numbered above BASE, and numbers unique.
seen=" "
for f in migrations/*.sql; do
  [ -e "$f" ] || continue
  n=$(num "$f")
  if [ -z "$n" ]; then
    fail "$f has no NNNNN_ number prefix"
    continue
  fi
  case "$seen" in *" $n "*) fail "two migrations have the number $n" ;; esac
  seen="$seen$n "
  if ! git cat-file -e "$base:$f" 2>/dev/null && [ "$n" -le "$top" ]; then
    fail "$f is new but its number is not above $top, the last migration of the base; renumber it"
  fi
done

if [ "$fails" -gt 0 ]; then
  echo "check-migrations: $fails problem(s) against $(git rev-parse --short "$base")" >&2
  exit 1
fi
echo "check-migrations: ok against $(git rev-parse --short "$base") (last migration there: $top)"
