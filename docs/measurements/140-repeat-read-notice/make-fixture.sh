#!/usr/bin/env bash
# Regenerate the fixtures deterministically. The repository holds this generator
# rather than the generated files, the same rule #132's log fixture follows.
set -euo pipefail
ws="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fx="$ws/fixture"
rm -rf "$fx"
mkdir -p "$fx/docs"

# One file carries the answer and needs a whole read: the prompt never names a
# constant, so grep finds only prose pointers. ~13 KB, enough that a second read
# is real bytes.
{
  echo '# Deployment dossier'
  echo
  echo 'The service port is recorded in the Effective values section below,'
  echo 'under a heading this file spells out rather than a constant name.'
  echo
  for i in $(seq 1 110); do
    printf 'divider %04d - unrelated prose, kept so the dossier has bulk.\n' "$i"
  done
  echo
  echo '## Effective values'
  echo
  echo '- ingress listener: 8080'
  echo '- admin listener: 9090'
  echo
  for i in $(seq 1 110); do
    printf 'appendix %04d - more unrelated prose after the values.\n' "$i"
  done
} > "$fx/service.conf"

# Decoys: mention ports, carry no answer.
for n in 1 2 3; do
  {
    printf '# Note %d\n\n' "$n"
    echo 'This note mentions port numbers in passing and is not the dossier.'
  } > "$fx/docs/note$n.md"
done

# --twice: the port is a digit string that appears nowhere in the reading order.
# The value is assembled from two files, and each file has to be read twice: the
# first pass collects the parts, which is unreadable until the second file names
# the order.
tw="$ws/fixture-twice"
rm -rf "$tw"
mkdir -p "$tw"
{
  echo '# Key file'
  echo
  echo 'The service port is not written here and is not written as a number'
  echo 'anywhere in this directory. It is assembled from digits kept in the vault.'
  echo
  echo '## Reading order'
  echo
  echo '1. Open the vault and record every entry it lists, in the order given.'
  echo '2. Open the ledger and apply the selection rule it states.'
  echo '3. Return to the vault and take the three digits the rule selects.'
  echo
  echo 'The numbers in this directory are mirrored endpoints, not listeners;'
  echo 'every one of them is a decoy.'
  echo
  for i in $(seq 1 90); do
    printf 'key-file padding %04d - prose that must be carried past.\n' "$i"
  done
} > "$tw/key.md"
{
  echo '# Vault'
  echo
  echo '## Entries'
  echo
  for i in $(seq 1 60); do
    printf 'entry %04d: %d\n' "$i" "$(( (i * 37 + 11) % 1000 ))"
  done
} > "$tw/vault.md"
{
  echo '# Ledger'
  echo
  echo '## Selection rule'
  echo
  echo 'Take the digit at position 1 of entry 7, the digit at position 2 of'
  echo 'entry 11, and the digit at position 3 of entry 23. Read them in that'
  echo 'order; they spell the service port.'
  echo
  echo 'The vault lists the entries. This ledger does not repeat them.'
  echo
  for i in $(seq 1 40); do
    printf 'ledger padding %04d - unrelated.\n' "$i"
  done
} > "$tw/ledger.md"

wc -c "$fx/service.conf" "$tw/"*.md
