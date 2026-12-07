# AniSeyra Backend

Go REST API for AniSeyra: PostgreSQL, users, roles and permissions, private
multi-platform releases, and account-bound licenses via Keygate.

## Structure

- cmd/server — process startup, configuration and graceful shutdown
- internal/config — database connection configuration
- internal/domain — typed public DTOs
- internal/store — PostgreSQL and embedded versioned SQL migrations
- internal/auth — password hashing, revocable hashed sessions and RBAC
- internal/httpapi — Huma routes, request/response validation and OpenAPI
- internal/keygate — provider integration, signed token validation, encrypted keys
- docs — operational/API usage

## Quick start

1. Copy .env.example to .env and set POSTGRES_PASSWORD and a strong
   BOOTSTRAP_ADMIN_PASSWORD (12–72 UTF-8 bytes). Set POSTGRES_USER and
   POSTGRES_DB if you want to change the defaults. No DATABASE_URL is required.
2. Run docker compose up -d --build.
3. The API listens at http://127.0.0.1:8080/api/v1. For local Swagger set
   ENABLE_DOCS=true before starting. Swagger UI: /swagger; OpenAPI: /openapi.json.
4. Sign in as BOOTSTRAP_ADMIN_LOGIN. Bootstrap creates the first administrator
   only; later restarts never reset an existing admin password.
5. Serve the admin SPA and proxy /api/v1 to this service on the same HTTPS
   origin. Do not expose the database or the storage directory publicly.

## Database configuration and local development

The Go server constructs a PostgreSQL connection URL from these environment variables:

| Variable | Default |
|---|---|
| POSTGRES_HOST | 127.0.0.1 |
| POSTGRES_PORT | 5432 |
| POSTGRES_DB | aniseyra |
| POSTGRES_USER | aniseyra |
| POSTGRES_PASSWORD | Required |
| POSTGRES_SSLMODE | disable (local / trusted internal network only) |

A non-empty DATABASE_URL overrides all six variables. Remove any old DATABASE_URL
from your environment and .env to use the new settings. Passwords in POSTGRES_PASSWORD
are plain values, not URL-encoded: the server escapes them automatically. In Compose,
use single quotes in .env when a value contains literal dollar signs. For remote
production databases prefer verify-full and appropriate CA configuration via DATABASE_URL.

Docker Compose reads .env and passes the same database name, user and password to
both services. Its backend uses the internal postgres hostname and port 5432;
DATABASE_URL remains an escape hatch. Changing initialization variables does not
change an existing PostgreSQL volume or its role password.

For native Go development (Go 1.24+, existing PostgreSQL, e.g. Windows 18), create
an empty aniseyra database first. Export the environment variables in the terminal:

~~~powershell
$env:POSTGRES_HOST = "127.0.0.1"
$env:POSTGRES_PORT = "5432"
$env:POSTGRES_DB = "aniseyra"
$env:POSTGRES_USER = "postgres"
$env:POSTGRES_PASSWORD = "YOUR_LOCAL_PASSWORD"
$env:POSTGRES_SSLMODE = "disable"
$env:BOOTSTRAP_ADMIN_LOGIN = "admin"
$env:BOOTSTRAP_ADMIN_PASSWORD = "YOUR_STRONG_ADMIN_PASSWORD"
$env:ENABLE_DOCS = "true"
Remove-Item Env:DATABASE_URL -ErrorAction SilentlyContinue
go mod download
go run ./cmd/server
~~~

Native Go does not automatically load .env; Docker Compose does. The server
uses loopback HTTP and ./data/builds by default when running natively.
Run go test ./...;
integration tests require TEST_DATABASE_URL pointing to a disposable database.
Module checksums are committed in go.sum; CI verifies that go mod tidy does not change the module lock.

## API

| Method | Route (prefix /api/v1) | Access |
|---|---|---|
| POST | /auth/register, /auth/login | Public, no email |
| GET / POST | /auth/me, /auth/logout | Session |
| GET / POST | /users | users.read / users.write |
| GET / DELETE | /users/{id} | users.read / users.write |
| PUT | /users/{id}/roles | Admin |
| GET | /roles, /permissions | roles.read |
| POST / PUT / DELETE | /roles, /roles/{id} | Admin |
| GET / POST | /releases | Valid license or publisher / releases.write |
| GET / PUT / DELETE | /releases/{id} | Licensed / publisher for edits |
| POST | /releases/{id}/builds | Publisher; raw binary |
| POST | /releases/{id}/publish | Publisher |
| DELETE | /builds/{id} | Publisher, draft only |
| GET | /builds/{id}/download | License owner or publisher |
| GET | /updates/{platform}/{architecture}?kind=apk&currentVersion=1.0.0 | License owner |
| GET | /licenses, /licenses/me | licenses.manage / own licenses |
| POST | /users/{id}/licenses | licenses.manage; bind existing Keygate key |
| POST | /licenses/{id}/action | licenses.manage |

Sessions are opaque random bearer tokens valid for 24 hours; only hashes are
stored. All permissions are checked from PostgreSQL on every request.
Registration creates a regular user with no admin privileges. Passwords use
bcrypt. User deletion is soft deletion to preserve authorship and license
ownership, revokes sessions and disables licenses. Built-in roles are protected.
All application tables and the migration ledger have created_at and updated_at.

## License ownership (Keygate)

Integration targets [Tabloy Keygate](https://keygate.app/docs). Configure a
non-floating user-activation plan for AniSeyra and create a license there.
Set KEYGATE_URL, KEYGATE_PRODUCT_ID and the pinned Ed25519 verification key
(KEYGATE_PUBLIC_KEY, from the product/server public-key endpoint) plus a random
LICENSE_ENCRYPTION_KEY (32 bytes, hex). For provider suspend/reinstate/revoke
also configure a product-scoped licenses:write API key. Keep Keygate private
behind the backend where possible and use HTTPS or a trusted internal network.

An administrator attaches the existing key to a user. The server activates it
with a random immutable account identifier (identifier_type=user). PostgreSQL
enforces unique provider license IDs and key hashes. License keys are encrypted
with AES-256-GCM and authenticated with the account identifier, never returned
by the API. Multiple licenses may belong to one account; one license cannot
belong to two accounts. There is no public transfer/claim endpoint. Deleted
accounts retain the ownership record. Only valid, enabled licenses are accepted
for updates and downloads; every protected request verifies current Keygate
status, signature, product, account identifier and expiry. Update entitlement
cutoffs are respected. Provider outages fail closed. Local disable is immediate;
provider suspend/reinstate/revoke require the scoped admin key. License creation
is done in Keygate itself, which supports email-based customers; AniSeyra
registration does not require email.

Back up the license encryption key outside the database. Provider operations
and database commits are not a distributed transaction: if a remote activation
or lifecycle action succeeds before a local failure, an administrator must
reconcile it in Keygate. Re-activation with the same account identifier is
idempotent.

## Releases and files

Each release has a SemVer version, patch notes, description, immutable author
snapshot, timestamps, status, and multiple platform/architecture/format builds.
Upload to drafts only, publish after all builds are available. Published builds
are immutable. Files are stored outside the database with random names, SHA-256
and metadata in PostgreSQL. Maximum upload is 256 MiB, at most two concurrent
uploads; this implementation buffers uploads in memory, so provision RAM
accordingly or replace with a streaming/object-storage adapter. Downloads
stream from disk. Back up the database and build storage together. Crashes can
leave orphaned files; reconcile these before pruning.

The update endpoint returns the best newer SemVer matching platform, architecture
and format and will not select prereleases for stable clients. Native Tauri
Updater manifests and Android package installer integration belong to the client
integration stage; the API exposes downloadUrl, sha256 and signature.
See [CI publication](docs/ci-publish.md).

## Deployment checklist

Use TLS at a reverse proxy; no direct access to PostgreSQL, storage or Keygate
admin endpoints. Set request body limit to 256 MiB and adequate upload/download
timeouts. Configure ingress rate limiting per actual client IP; backend limits
use the immediate peer IP and are per instance. Keep Swagger disabled in
production (it loads pinned third-party assets). Protect env files and CI secrets,
back up storage and DB, run integration tests and a real Keygate test before
production. No credentials or release files are public. The release API does
not itself prevent a modified client from running offline.

## Optional combined deployment

Clone aniseyra-backend and aniseyra-admin into sibling directories. Run
from aniseyra-backend:

    docker compose -f compose.yaml -f compose.admin.yaml up -d --build

Admin UI: http://127.0.0.1:8081 (local only). Publish using your HTTPS reverse proxy.
