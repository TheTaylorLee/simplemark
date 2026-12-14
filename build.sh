#!/bin/sh
set -e

workspace=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

if docker network inspect talnet >/dev/null 2>&1; then
    set -- --network talnet "$@"
fi

docker build -t simplemark:test "$workspace"
docker run --rm --name simplemark-test -p 2222:8090 \
    -v "$workspace/data:/data" \
    -v /var/run/docker.sock:/var/run/docker.sock \
    -v "/media:/media:ro" \
    -v "/home/taylor/github/docker/stacks:/opt/stacks:ro" \
    -v "/home/taylor/github/docker/stacks:/app/data/projects:ro" \
    -e "DOCKER_STACKS=/opt/stacks:/app/data/projects" "$@" simplemark:test