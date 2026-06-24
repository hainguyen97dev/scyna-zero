# Auth service (P1)

RS256 JWT issuer + JWKS endpoint for the scyna-impl stack.

## Endpoints

| Path | Engine subject | Auth | Purpose |
|---|---|---|---|
| `/auth/login` | `API.auth.login` | none (this IS the auth) | verify credentials → JWT |
| `/auth/jwks`  | `API.auth.jwks`  | none (public) | publish public keys so other services verify tokens locally |

## Storage

Production uses ScyllaDB. Default in dev/test is in-memory so the service runs
without infrastructure. Pick with `--storage=memory|scylla`.

Schema (deploy/scylla/schema.cql):
- keyspace `auth_ks`, table `users(id, email, password_hash, scope, created_at)`
- secondary index `users_email_idx` on `email`

## Run locally (no infra)

```bash
go run ./services/auth/cmd/authsvc
```

Embeds NATS, uses in-memory storage, seeds three demo users:
- alice@example.com / alice123 (scope `chat:read chat:write`)
- bob@example.com   / bob123   (scope `chat:read chat:write`)
- carol@example.com / carol123 (scope `chat:read`)

Logs the embedded NATS URL on startup. Use `--embed-nats=false` and
`--nats=nats://host:4222` to point at an external NATS instead.

## Run locally (with Scylla + NATS)

```bash
docker compose -f deploy/docker-compose.yml up -d
docker exec -i scyna-impl-scylla cqlsh < deploy/scylla/schema.cql

go run ./services/auth/cmd/authsvc \
  --embed-nats=false \
  --nats=nats://localhost:4222 \
  --storage=scylla \
  --scylla-hosts=localhost:9042 \
  --scylla-keyspace=auth_ks \
  --issuer=auth-svc \
  --ttl=1h
```

## Run with real RSA keys from disk

The service expects PKCS#8 PEM (`-----BEGIN PRIVATE KEY-----`) or PKCS#1 PEM
(`-----BEGIN RSA PRIVATE KEY-----`). kid defaults to "current" / "next" —
the JWKS endpoint exposes them in that order so verifiers know which to use.

```bash
go run ./services/auth/cmd/authsvc \
  --key=./keys/auth-current.pem \
  --next-key=./keys/auth-next.pem
```

> Production keys should come from a secrets manager (Vault, AWS KMS, …).
> Without `--key`, the service generates an in-memory dev keypair at startup —
> fine for local testing, useless across restarts.

## Flag reference

| Flag | Env | Default | Purpose |
|---|---|---|---|
| `--nats` | `NATS_URL` | `nats://127.0.0.1:4222` | NATS URL |
| `--embed-nats` | `EMBED_NATS` | `true` | start an embedded NATS for the demo |
| `--storage` | `STORAGE` | `memory` | `memory` or `scylla` |
| `--scylla-hosts` | `SCYLLA_HOSTS` | `127.0.0.1:9042` | comma-separated Scylla hosts |
| `--scylla-keyspace` | `SCYLLA_KEYSPACE` | `auth_ks` | existing keyspace |
| `--key` | `AUTH_KEY` | (empty) | path to current RSA private key |
| `--next-key` | `AUTH_NEXT_KEY` | (empty) | path to next RSA private key (rotation) |
| `--issuer` | `AUTH_ISSUER` | `auth-svc` | JWT `iss` claim |
| `--ttl` | — | `1h` | JWT lifetime |

## Testing

```bash
GOWORK=off go test ./services/auth/...
```

| File | Layer | What it covers |
|---|---|---|
| `login_test.go` | unit | happy path, wrong password, missing user, empty fields, default TTL, end-to-end token verify via JWK |
| `jwks_test.go` | unit | current + next key, JWK shape (alg/kty/use/n/e are base64url-decodable) |
| `storage/memory_test.go` | unit | create/find/duplicate, defensive copies |
| `integration_test.go` | integration | embedded NATS + transport/nats + engine — full request/reply round trip; safe Code+Message survives the wire |
