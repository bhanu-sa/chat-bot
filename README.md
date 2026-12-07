# FAQ chatbot

Stateless FAQ backend. Each request answers one question from that site's help articles. It stores no chats and keeps no conversation memory.

Articles live in Qdrant. Gemini embeds them (`gemini-embedding-001`, 768 numbers) and writes the reply. A question that does not match an article well enough (`MIN_SCORE`) is answered with a fixed "I don't have an answer" line and no model is called. Claude is an optional answer provider (`ANSWER_PROVIDER=anthropic`).

## Run locally

```bash
docker run -d --name faq-qdrant -p 6333:6333 -p 6334:6334 qdrant/qdrant
cp .env.example .env        # set GEMINI_API_KEY and SITES
set -a && source .env && set +a
go run ./cmd/server
go run ./cmd/seed           # loads data/faqs.json
```

Open [http://127.0.0.1:8080](http://127.0.0.1:8080) to try it. The Qdrant client uses gRPC on port **6334**. On `127.0.0.1` with a single site in `SITES`, requests without a key are accepted for that site. Behind a proxy this shortcut does not apply.

If startup says the collection has a different vector size, delete it and start again: `curl -X DELETE http://127.0.0.1:6333/collections/faqs`.

## Articles

`data/faqs.json` is the source of truth. Edit it and run `go run ./cmd/seed`. Each article gets a stable id from its site, category, and question, so running it again updates articles instead of duplicating them.

| Variable | Default |
| --- | --- |
| `API_URL` | `http://127.0.0.1:8080` |
| `SITE_ID` | `teacher-app` |
| `SITE_API_KEY` | empty, accepted only from localhost |
| `FAQ_FILE` | `data/faqs.json` |

An article can also be saved directly. `"is_active": false` hides it from search.

```bash
curl -s -X POST $API_URL/v1/faqs \
  -H "Content-Type: application/json" -H "Authorization: Bearer $SITE_API_KEY" \
  -d '{"site_id":"teacher-app","category":"Account","question":"How do I reset my password?","answer":"Open settings and choose Reset password."}'
```

`GET /v1/faqs` lists every article for the site, including hidden ones. `POST /v1/faqs/reindex` re-embeds them all.

## Chat

One question per request. No session id, no history.

```bash
curl -s -X POST $API_URL/v1/chat \
  -H "Content-Type: application/json" -H "Authorization: Bearer $SITE_API_KEY" \
  -d '{"site_id":"teacher-app","message":"How do I delete my account?"}'
```

A match returns `{"answer":"...","faq_ids":["..."],"matched":true}`. No match returns:

```json
{"answer":"I don't have an answer for that in the help articles.","faq_ids":[],"matched":false}
```

## Websites

`SITES` is a comma-separated list of `site-id:api-key`. The server keeps only a SHA-256 hash of each key. Each site only ever sees its own articles. Site routes need `Authorization: Bearer <key>`, and the `site_id` in the body must match. Anything else is `401`. Each site is limited to 60 requests per minute.

The key must stay on your website's server. The browser sends the question to your own backend, and your backend calls `/v1/chat` with the key.

## Deploy

Qdrant runs on Qdrant Cloud, so the server only runs the Go API and Caddy. On a Linux server with Docker and a hostname pointing at it:

```bash
git clone <this repo> && cd chat-bot
# create .env: GEMINI_API_KEY, QDRANT_URL (https://...cloud.qdrant.io:6334), QDRANT_API_KEY,
# SITES (long random key, for example `openssl rand -hex 32`)
DOMAIN=help-api.example.com docker compose up -d --build
```

Caddy gets an HTTPS certificate for `DOMAIN` and exposes only `/v1/*` and `/health`. The tester page and the API port stay private. Load the articles from your own computer:

```bash
API_URL=https://help-api.example.com SITE_API_KEY=<the key> go run ./cmd/seed
```

To run Qdrant on the same server instead, add a `qdrant/qdrant` service and set `QDRANT_URL=http://qdrant:6334`.

## Environment

| Variable | Required | Default |
| --- | --- | --- |
| `PORT` | no | `8080` |
| `QDRANT_URL` | yes | gRPC, for example `http://127.0.0.1:6334` |
| `QDRANT_API_KEY` | no | |
| `QDRANT_COLLECTION` | no | `faqs` |
| `GEMINI_API_KEY` | yes | |
| `GEMINI_EMBED_MODEL` | no | `gemini-embedding-001` |
| `GEMINI_CHAT_MODEL` | no | `gemini-3.5-flash-lite` |
| `EMBED_DIM` | no | `768` |
| `ANSWER_PROVIDER` | no | `gemini`. `anthropic` uses Claude. |
| `ANTHROPIC_API_KEY`, `ANTHROPIC_MODEL` | when `anthropic` | |
| `ANTHROPIC_WORKSPACE_ID` | when the Claude key is org-scoped | `wrkspc_...` |
| `MIN_SCORE` | no | `0.68` |
| `SITES` | yes | `teacher-app:sk_...` |
| `ALLOWED_ORIGINS` | no | none |

Changing the embedding model means deleting the collection and loading the articles again. Old vectors cannot be mixed with new ones. The server logs embed, Qdrant, and answer latency. It never logs keys or question text.
# chat-bot
# chat-bot
# chat-bot
