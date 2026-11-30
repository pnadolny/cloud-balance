#!/bin/sh
cd "$(dirname "$0")" || exit 1
exec go run ./cmd/cloudbalance -addr 127.0.0.1:8080 -db data/cloudbalance.db
