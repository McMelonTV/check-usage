#!/usr/bin/env bash
# Runs the same steps with the Go and the Blood program and compares what they print, send and save.
#
#   blood/parity/run.sh                    build both, run everything
#   blood/parity/run.sh server             run one group from cases/
#   blood/parity/run.sh server "odd 3"     run the cases of a group whose name contains the text
#
# SKIP_BUILD=1 reuses the last build. BLOOD picks another blood program, CONTAINER another podman.
set -euo pipefail

here=$(dirname "$(readlink -f "$0")")
repo=$(readlink -f "$here/../..")
build=$here/build
container=${CONTAINER:-podman}

if [[ -z ${SKIP_BUILD:-} ]]; then
  rm -rf "$build"
  mkdir -p "$build/src" "$build/go" "$build/blood"
  package=github.com/McMelonTV/check-usage/internal/cli
  (cd "$repo" && CGO_ENABLED=0 go build -ldflags "-X $package.Version=v20 -X $package.Commit=abcdef0123" -o "$build/go/check-usage" .)
  # Blood has no linker flags for this, so the version goes into a copy of the source.
  (cd "$repo/blood" && git ls-files -co --exclude-standard . ':!parity' | tar -cf - -T -) | tar -xf - -C "$build/src"
  perl -pi -e 's/(VERSION: str = )"[^"]*"/$1"v20"/; s/(COMMIT: str = )"[^"]*"/$1"abcdef0"/' "$build/src/cli/version.blood"
  (cd "$build/src" && BLOOD_CPU=generic "${BLOOD:-blood}" build check_usage.main -o "$build/blood/check-usage")
fi

"$container" build -q -t check-usage-parity - < "$here/Containerfile" > /dev/null
rm -rf "$build/results"
mkdir -p "$build/results"

groups=()
if [[ $# -gt 0 ]]; then groups=("$1"); else for file in "$here"/cases/*.py; do groups+=("$(basename "$file" .py)"); done; fi

# No network: the providers are fakes inside the container.
for group in "${groups[@]}"; do
  "$container" run --rm --network=none --tmpfs /h \
    -v "$here:/parity:ro" -v "$build/go:/bin-go:ro" -v "$build/blood:/bin-blood:ro" -v "$build/results:/results" \
    check-usage-parity bash /parity/inside.sh "$group" "${2:-}" > "$build/results/$group.log" 2>&1 &
done
wait

status=0
for group in "${groups[@]}"; do
  log=$build/results/$group.log
  count() { grep -c "^$1 " "$log" || true; }
  echo "$group: $(count same) same, $(count known) known differences, $(count DIFFER) new differences, $(count BROKEN) broken"
  grep -E '^(DIFFER|BROKEN) ' "$log" | sed 's/^/  /' || true
  if ! grep -q '^finished$' "$log"; then echo "  stopped early"; status=1; fi
  if grep -qE '^(DIFFER|BROKEN) ' "$log"; then status=1; fi
done
echo "Details: $build/results"
exit $status
