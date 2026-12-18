#!/bin/sh
# Compare the reviewed policies with GitHub without changing repository settings.
set -eu
repo=repos/arocomputer/diffuse
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

gh api "$repo/rulesets?includes_parents=true" > "$tmp/index"
for file in .github/rulesets/*.json; do
    name=$(jq -er '.name' "$file")
    id=$(jq -er --arg name "$name" '[.[] | select(.name == $name)] | if length == 1 then .[0].id else error("Missing or ambiguous ruleset: " + $name) end' "$tmp/index")
    gh api "$repo/rulesets/$id" > "$tmp/live"
    # GitHub inserts these review defaults even when no reviewers are required.
    jq -S '{name,target,enforcement,bypass_actors,conditions,rules}
        | (.rules[] | select(.type == "pull_request").parameters) |=
          del((.required_reviewers | select(. == [])),
              (.dismissal_restriction | select(. == {"enabled":false,"allowed_actors":[]})),
              (.require_extra_approval_for_unattributed_changes | select(. == true)))' "$tmp/live" > "$tmp/actual"
    jq -S . "$file" > "$tmp/expected"
    diff -u "$tmp/expected" "$tmp/actual"
    echo "$name matches"
done
