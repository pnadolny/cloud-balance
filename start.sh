#!/bin/sh
cd "$(dirname "$0")" || exit 1
exec go run ./cmd/cloudbalance -addr 0.0.0.0:8080 -db data/cloudbalance.db
