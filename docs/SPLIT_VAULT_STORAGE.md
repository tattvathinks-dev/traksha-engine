# PostgreSQL Split-Vault Storage

Start the two local PostgreSQL 16 vaults from the repository root:

```powershell
docker compose up -d
```

Vault A is available on `localhost:5433`; Vault B (PostGIS) is available on
`localhost:5434`. Each database has its own persistent volume and private
container network. The initialization scripts in `db-migrations/` run when a
database volume is first created.

Configure the API process with both database URLs to enable PostgreSQL mode:

```powershell
$env:VAULT_A_DATABASE_URL = "postgres://traksha:traksha_vault_a_local_only@localhost:5433/traksha_identity?sslmode=disable"
$env:VAULT_B_DATABASE_URL = "postgres://traksha:traksha_vault_b_local_only@localhost:5434/traksha_commercial?sslmode=disable"
$env:VAULT_A_ENCRYPTION_KEY = "replace-with-a-persistent-secret"
$env:SESSION_SIGNING_KEY = "replace-with-at-least-32-random-bytes"
Set-Location backend-go
go run ./cmd/api
```

Set both database URLs or neither; setting only one causes startup to fail.
When both are unset, the API keeps using the in-memory fallback. Configure a
stable `VAULT_A_ENCRYPTION_KEY` in deployed environments so encrypted payout
details remain decryptable across restarts. If it is unset, the store derives
the encryption key from `SESSION_SIGNING_KEY`, or uses a process-local random
key for local development.

Vault B queries and inserts contain no user ID, assignment ID, UPI value, or
client GPS coordinates. Contributor-to-proof audit links and wallet records
remain in Vault A. Cross-vault writes commit the anonymous Vault B record
before the Vault A wallet transaction; in the rare case Vault A subsequently
fails to commit, only an unlinked anonymous proof can remain.

Voice submissions persist their anonymous metadata and URI in Vault B, but the
raw audio bytes are not stored by this SQL backend. A privacy-reviewed,
PII-scrubbed media object store is needed before audio retention is enabled.
