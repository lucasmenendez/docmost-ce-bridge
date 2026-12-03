#!/usr/bin/env sh
set -eu

: "${BRIDGE_URL:?set BRIDGE_URL, for example https://bridge.example.com}"
: "${BRIDGE_TOKEN:?set BRIDGE_TOKEN}"

auth="Authorization: Bearer ${BRIDGE_TOKEN}"

curl -fsS -H "$auth" "$BRIDGE_URL/bridge/v1/info"
curl -fsS -H "$auth" "$BRIDGE_URL/bridge/v1/spaces"
curl -fsS -G -H "$auth" --data-urlencode "q=authentication" "$BRIDGE_URL/bridge/v1/search"

: "${PAGE_ID:?set PAGE_ID}"
curl -fsS -H "$auth" "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID?format=markdown"
