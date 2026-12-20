# REST API

The web UI uses only the versioned REST API under `/api/v1`, so anything the UI does can be
scripted.

- OpenAPI 3.1 document: `GET /api/v1/openapi.json` on a running panel, also committed as
  [`docs/api/openapi.json`](api/openapi.json) and printed by `hearthkeep openapi`.
- Errors use RFC 9457 problem details (`application/problem+json`).

The panel does not serve an interactive docs page itself: those viewers load scripts from
CDNs, which the panel's Content Security Policy forbids. Open the JSON in any OpenAPI viewer
instead (e.g. Swagger Editor, Scalar, or your IDE).

## Authentication

Browser clients sign in with `POST /api/v1/auth/login` and receive an `hk_session` cookie plus a
`csrfToken`. Every `POST`, `PUT`, `PATCH` and `DELETE` must send that token in the
`X-CSRF-Token` header and use a JSON body.

```bash
curl -c jar -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"…"}' http://panel:8420/api/v1/auth/login
# → {"user":{…},"csrfToken":"…","version":"…"}
curl -b jar http://panel:8420/api/v1/host
```

Personal API tokens for scripts are planned for a later milestone.
