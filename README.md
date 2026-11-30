# Cloud Balance

A local cash ledger. One Go program, one SQLite file. Transactions, cash flow, and payees.

The Java App Engine app and the Angular app under `cb2/` are the previous version. They are not how you run this.

## Requirements

- Go 1.26 or newer (`go version`)
- For a one-time import from the old Cloud project: the gcloud CLI, signed in as an account that can read Datastore on `mycloudbalance`. Install steps are below.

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

## Install the gcloud CLI

Skip this if `gcloud version` already prints a version. You only need it for the import.

This Mac’s system Python is 3.9.6, and the current gcloud CLI will not start on it. Install Python 3.14 beside it. Do not replace the system Python.

```
cd ~/Downloads
curl -O https://www.python.org/ftp/python/3.14.10/python-3.14.10-macos11.pkg
open python-3.14.10-macos11.pkg
```

Click through the installer. Then, from the extracted SDK folder:

```
export CLOUDSDK_PYTHON=/Library/Frameworks/Python.framework/Versions/3.14/bin/python3
./install.sh
```

Answer Y to add `gcloud` to your `PATH`. Open a new terminal and check:

```
gcloud version
```

If a new terminal still picks Python 3.9, add this line to `~/.zshrc` and open another terminal:

```
export CLOUDSDK_PYTHON=/Library/Frameworks/Python.framework/Versions/3.14/bin/python3
```

An Intel Mac uses `google-cloud-cli-darwin-x86_64.tar.gz` instead of the `darwin-arm` archive. The rest of the steps are the same.

If you already use Homebrew:

```
brew update && brew install --cask gcloud-cli
```

Other systems are covered in Google's install guide: https://cloud.google.com/sdk/docs/install

## Import from Google Cloud

Do this once, into an empty database. The command refuses to write if `data/cloudbalance.db` already has payees or transactions. It does not keep a connection to Datastore afterward.

1. Sign in and confirm the project still exists:

```
gcloud auth login
gcloud auth application-default login
gcloud projects describe mycloudbalance
```

Application-default login is the one the import uses. The account needs Datastore read access on that project.

2. Import:

```
go run ./cmd/import -project mycloudbalance -db data/cloudbalance.db
```

The command lists Datastore namespaces, uses the one that has payees under the old `ACCOUNT` / `DEFAULT_ACCOUNT`, and prints a report:

- namespace used
- payee and transaction counts, source versus written
- source dollar total and SQLite cents
- earliest and latest date
- payees whose type was missing and stored as other
- skipped rows and payee-name mismatches

Those written counts should match the converted rows before you treat the file as the ledger. Spot-check a few dates and memos in the app.

If more than one namespace has payees, the command stops and lists them. Re-run with the id you want:

```
go run ./cmd/import -namespace 1234567890 -db data/cloudbalance.db
```

Use `-namespace '(default)'` only if the ledger was stored in the empty namespace.

3. Start the app and look at the transactions.

If the Cloud project is gone, billing is closed, or Datastore returns an error, skip the import. `go run ./cmd/cloudbalance` starts with an empty ledger.

To import again, delete `data/cloudbalance.db` first (and `data/cloudbalance.db-wal` and `data/cloudbalance.db-shm` if they are there). Do that only when you mean to replace the local file.

## Tests

```
go test ./internal/...
```
