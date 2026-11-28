#!/usr/bin/env bash
set -euo pipefail

fixture_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(git -C "$fixture_dir" rev-parse --show-toplevel)
source_commit=1a58b856d7de19de8669b7072872986d2fa1604a
fixture_tmp=$(mktemp -d)
trap 'rm -rf -- "$fixture_tmp"' EXIT

# git archive 隔离旧模型，既不切换当前分支，也不注册另一个 worktree。
git -C "$repo_root" archive "$source_commit" | tar -x -C "$fixture_tmp"
cp -- "$fixture_dir/legacy-generator.go.txt" "$fixture_tmp/migration-fixture.go"
(
	cd -- "$fixture_tmp"
	go run ./migration-fixture.go -out "$fixture_tmp/legacy-main.sqlite"
)
mv -- "$fixture_tmp/legacy-main.sqlite" "$fixture_dir/legacy-main.sqlite"
mv -- "$fixture_tmp/legacy-main.json" "$fixture_dir/legacy-main.json"
printf 'Generated synthetic legacy SQLite from %s\n' "$source_commit"
