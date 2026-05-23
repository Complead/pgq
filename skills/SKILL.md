---
name: pgq
description: Query PostgreSQL databases via SSH tunnels. Use when the user asks to run SQL queries, check database state, inspect tables, or interact with any PostgreSQL database.
---

# pgq — PostgreSQL Query Tool

Executes SQL queries against PostgreSQL databases, optionally through SSH tunnels.

## Binary

The binary is installed at `~/.pgq/bin/pgq` (or `pgq.exe` on Windows).

Run it as:

```bash
~/.pgq/bin/pgq --help
```

## Configuration

Connection profiles are stored in `~/.config/pgq/profiles.json`:

```json
{
  "profiles": {
    "my-db": {
      "dsn": "postgres://user:pass@localhost:25063/dbname?sslmode=require",
      "tunnel": "25063:remote-db-host.com:25060 user@ssh-host -i ~/.ssh/id_rsa"
    },
    "local": {
      "dsn": "postgres://postgres:postgres@localhost:5432/mydb?sslmode=disable",
      "tunnel": ""
    }
  }
}
```

- `dsn` — PostgreSQL connection string (use localhost when tunneling)
- `tunnel` — optional SSH tunnel spec: `localPort:remoteHost:remotePort user@sshHost [ssh flags]`

## Usage

### List profiles

```bash
~/.pgq/bin/pgq --profiles
```

### Query with a profile

```bash
~/.pgq/bin/pgq --profile my-db "SELECT count(*) FROM tasks"
```

### Query with explicit connection

```bash
~/.pgq/bin/pgq --dsn "postgres://user:pass@localhost:5432/db" "SELECT 1"
```

### With SSH tunnel (no profile)

```bash
~/.pgq/bin/pgq \
  --tunnel "25063:db.host.com:25060 devops@ssh-host -i ~/.ssh/id_rsa" \
  --dsn "postgres://user:pass@localhost:25063/dbname?sslmode=require" \
  "SELECT now()"
```

## Flags

| Flag | Description |
|------|-------------|
| `--profile` | Profile name from profiles.json |
| `--dsn` | PostgreSQL connection string (required if no profile) |
| `--tunnel` | SSH tunnel spec (optional) |
| `--format` | Output: `table` (default), `csv`, `json` |
| `--timeout` | Query timeout (default 30s) |
| `--if-port-used` | Action when tunnel port is occupied: `fail` (default), `kill`, `reuse` |
| `--profiles` | List available profiles and exit |

## Guidelines

- If tunnel port is occupied: first try `--if-port-used reuse`, if the query fails — retry with `--if-port-used kill`
- Use `--profile` when user mentions a known database name
- Use `--format json` when processing results programmatically
- Use `--format table` when showing results to the user
- Always add `LIMIT` for potentially large result sets
- The SSH tunnel is established and torn down automatically per invocation
- If a profile's DSN has placeholder credentials, ask the user to update `~/.config/pgq/profiles.json`
