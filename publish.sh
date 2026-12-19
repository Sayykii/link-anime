#!/usr/bin/env bash
# Build the committed app and optionally publish it for a separate Dockhand rollout.
set -euo pipefail

usage() {
    cat <<'HELP'
Usage: ./publish.sh [--push-version | --push]
  No arguments    Build and smoke-test locally
  --push-version  Also publish the commit tag
  --push          Publish the commit tag, then update latest

Set LINK_ANIME_REGISTRY or run git config --local link-anime.registry HOST[:PORT].
HELP
}

if (( $# > 1 )); then usage >&2; exit 2; fi
mode=${1:-}
case "$mode" in
    ""|--push-version|--push) ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
esac

cd "$(dirname "$0")"
if [[ -n $mode ]]; then
    registry=${LINK_ANIME_REGISTRY:-$(git config --local --get link-anime.registry || true)}
    # Docker treats an unqualified name as a namespace on Docker Hub.
    if [[ ! $registry =~ ^[a-zA-Z0-9][a-zA-Z0-9.-]*(:[0-9]+)?$ ]] ||
       [[ $registry != localhost && $registry != *.* && $registry != *:* ]]; then
        echo 'Set LINK_ANIME_REGISTRY to a registry hostname with a domain or port, without a scheme or path.' >&2
        exit 2
    fi
    image="$registry/link-anime"
fi

revision=$(git rev-parse HEAD)
tag=$(git rev-parse --short=12 "$revision")
echo "Building committed revision $revision. Uncommitted edits are excluded."
idfile=$(mktemp)
container=
cleanup() {
    if [[ -n $container ]]; then docker rm -f "$container" >/dev/null || true; fi
    rm -f "$idfile"
}
trap cleanup EXIT

# Keep local settings and library data out of the build context.
git archive "$revision" Dockerfile entrypoint.sh go.mod go.sum frontend cmd internal |
    docker build --build-arg "LINK_ANIME_VERSION=$tag" --label "org.opencontainers.image.revision=$revision" --iidfile "$idfile" -
id=$(cat "$idfile")
container=$(docker run -d --network none --tmpfs /app/data --tmpfs /data:mode=1777 "$id")
for attempt in {1..30}; do
    if docker exec "$container" wget -q -T 5 -O /dev/null http://127.0.0.1:8787/api/auth/check 2>/dev/null &&
       docker exec "$container" test -s /app/data/link-anime.db; then
        echo "Smoke test passed for $id"
        break
    fi
    if (( attempt == 30 )) || [[ $(docker inspect -f '{{.State.Running}}' "$container") != true ]]; then
        docker logs --tail 20 "$container" >&2
        echo 'Smoke test failed. Nothing published.' >&2
        exit 1
    fi
    sleep 1
done

if [[ -z $mode ]]; then
    docker image tag "$id" "link-anime:$tag"
    echo "Local build only. Image: link-anime:$tag"
    exit 0
fi
docker image tag "$id" "$image:$tag"
docker image push "$image:$tag"
echo "Published $image:$tag"
if [[ $mode == --push ]]; then
    docker image tag "$id" "$image:latest"
    docker image push "$image:latest"
    echo "Published $image:latest"
fi
