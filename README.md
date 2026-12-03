# Cloud Balance

A local cash ledger. One Go program, one SQLite file. Transactions, cash flow, and payees.

## Requirements

- Go 1.26 or newer (`go version`)

## Run

From the repository root:

```
go run ./cmd/cloudbalance
```

Open http://127.0.0.1:8080. The database file is created at `data/cloudbalance.db` if it does not exist. That directory is gitignored.

Flags:

```
go run ./cmd/cloudbalance -addr 127.0.0.1:8080 -db data/cloudbalance.db
```

Stop it with Ctrl+C. The SQLite file keeps the ledger.

## Tests

```
go test ./internal/...
```
