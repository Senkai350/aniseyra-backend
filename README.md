# AniSeyra Backend

Go REST API for AniSeyra: PostgreSQL, users, roles and permissions, private
multi-platform releases, and native account-bound licenses.

## Structure

- cmd/server — process startup, configuration and graceful shutdown
- internal/config — database connection configuration
- internal/domain — typed public DTOs
- internal/store — PostgreSQL and embedded versioned SQL migrations
- internal/auth — password hashing, revocable hashed sessions and RBAC
- internal/httpapi — Huma routes, request/response validation and OpenAPI
- internal/licensing — plans, account licenses, device challenges, offline grants and audit history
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
| GET | /users/options?q=login&limit=30 | users.read or licenses.manage; minimal user search |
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
| POST | /users/{id}/licenses | licenses.manage; issue license from plan |
| POST | /licenses/{id}/action | licenses.manage |
| GET / POST / PUT | /license-plans, /license-plans/{id} | licenses.manage |
| PUT | /licenses/{id}/terms | licenses.manage |
| POST | /licenses/{id}/challenge, /licenses/{id}/activate | License owner |
| GET / DELETE | /licenses/{id}/devices, /licenses/{id}/devices/{deviceId} | Owner or licenses.manage |
| GET | /licenses/{id}/events | licenses.manage |
| GET | /licensing/public-key | Public (if signing configured) |

Sessions are opaque random bearer tokens valid for 24 hours; only hashes are
stored. All permissions are checked from PostgreSQL on every request.
Registration creates a regular user with no admin privileges. Passwords use
bcrypt. User deletion is soft deletion to preserve authorship and license
ownership, revokes sessions and disables licenses. Built-in roles are protected.
All application tables and the migration ledger have created_at and updated_at.

## Native licensing

No external service, API key or user-entered license key is required. In admin,
create or select a plan and issue a license directly to an account. Default
plans: Lifetime (three devices) and Trial (seven days, one device). Plan terms
are copied on issuance, not retroactively changed by editing the plan. Disable
a plan to stop new issuance; update individual licenses via the terms endpoint.
Ownership cannot be changed. Revocation is permanent; suspension is reversible.
Expiry is calculated from PostgreSQL time. Device limits apply per license,
not across all licenses of an account. Feature codes are metadata for client
or future server feature checks. All mutation operations create audit events
for licenses; plan edits are not part of the per-license event stream.

Migration 002 deliberately drops the old external licenses and initializes an
empty native licenses table. Existing users, roles and releases are preserved.
Back up the DB before migration. There is no conversion or legacy plan.
See [client protocol](docs/licensing.md).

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

Use TLS at a reverse proxy; no direct access to PostgreSQL, storage. Set request body limit to 256 MiB and adequate upload/download
timeouts. Configure ingress rate limiting per actual client IP; backend limits
use the immediate peer IP and are per instance. Keep Swagger disabled in
production (it loads pinned third-party assets). Protect env files and CI secrets,
back up storage and DB, run integration tests and a client activation test before production. No credentials or release files are public. The release API does
not itself prevent a modified client from running offline.

## Optional combined deployment

Clone aniseyra-backend and aniseyra-admin into sibling directories. Run
from aniseyra-backend:

    docker compose -f compose.yaml -f compose.admin.yaml up -d --build

Admin UI: http://127.0.0.1:8081 (local only). Publish using your HTTPS reverse proxy.

## Pre-production database policy

AniSeyra has not shipped to production yet. Strict backwards-compatible migrations
are not required at this stage: schema changes and explicitly documented local
database resets are allowed. Never apply a destructive reset to a production
or shared database without explicit approval. Current migrations run normally;
there is no automatic database reset on startup.

## Social API

Authenticated /api/v1/social routes expose account search, profiles, friendship
requests, blocks, private per-viewer notes, profile images and presence. PNG/JPEG
images are validated and re-encoded, stored in PostgreSQL (4 MiB limit, 2048px
maximum dimension), and returned as authenticated data URLs. Profile avatarURL
and bannerURL are relative authenticated API routes. Watching activity is opt-in,
visible to accepted friends only, and expires 90 seconds after the last heartbeat.
The last heartbeat from an account wins across devices. Blocking removes friendship
and suppresses search/presence. No public image directory is exposed.
