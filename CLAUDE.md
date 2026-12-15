# Handoff: arXivSignal

Resume/portfolio AI-engineering project, meant to be genuinely useful. Go pipeline: arXiv + USPTO patents + SEC Form D
→ filter → embeddings in S3 Vectors → streaming clusters → **field-state compression** (the core problem) → public
observatory + cited chat + MCP server. `README.md` is the public description; this file is what the next agent needs.

## Current state (2026-12-15)

- Milestone **M0 (scaffold) done**: config, `internal/httpx`, `internal/claude` (WIF), `internal/cost`, `cmd/asig`.
- Next: **M1**, arXiv RSS ingest + normalize + SQLite store + three-stage filter + ~150 hand-labelled items.
- Milestones: M0 scaffold · M1 arXiv + filter · M2 embeddings + retrieval eval (Cohere v4 vs Titan v2, hybrid vs
  vector) · **M3 field state v1 + compression eval** · M4 patents, Form D, convergence · M5 MCP server + weekly deep
  pass · M6 AWS backend (Terraform) · M7 site (observatory + chat + defenses) · M8 polish.

## Rules

- **Public repo.** Never commit secrets, contact emails, `.env`, Terraform state or `terraform.tfvars`. The SEC
  contact address comes from `SEC_USER_AGENT` at runtime.
- **Never guess SDK APIs.** Check the module source in `$(go env GOMODCACHE)` or the official docs first.
- **Cost:** the user watches spend. Explain any paid test call before running it. Tests never reach real APIs.
  Every model call goes through `internal/cost` so budgets can be enforced: $100/month field-state analysis,
  $1/day public chat (then search-only until midnight ET).
- Surface decisions with a recommendation, then get on with it.

## Decisions (with the reason)

- **Go**, Lambda `provided.al2023` arm64, single `bootstrap` per command, pure-Go deps only (no cgo).
- **S3 Vectors** in ENHANCED mode for hybrid search. Terraform can't set text-search config yet: do it with one SDK call.
- **Bedrock embeddings**, Cohere Embed v4 proposed (96 texts/call, query/document modes); M2 eval decides vs Titan v2.
- **Field state is edited, never regenerated**: Opus returns edit operations; versions are kept ("as of" views).
- **Chat answers** use Claude `search_result` blocks for sentence-level citations. Opus/Sonnet 5.5 reject forced
  `tool_choice`, so pass retrieved chunks in the user message.
- **Models:** Haiku 5.5 for screening, digests and default chat; Sonnet 5.5 for synthesis chat; Opus 5.5 for field state.
- **Frontend:** static Vite + React + assistant-ui (MIT) on S3/CloudFront. Full chat apps (Open WebUI etc.) rejected.
- **Defenses** for the public chat: WAF ban list + rate rule, per-client $ quota, global $1/day breaker, answer cache.

## Verified facts that bite (don't relearn them)

- arXiv: ≤1 request per 3 s, one connection; combined RSS feeds cap at 2,000 items → fetch per category, dedupe.
  OAI-PMH moved to `https://oaipmh.arxiv.org/oai`.
- PatentsView API is gone (March 2026). Use USPTO weekly bulk XML (no key, has abstracts and CPC).
- SEC: ≤10 req/s and a declared User-Agent with contact, or 403.
- `lambdaurl` streaming writer has no `Flush()`; CloudFront's 30 s origin timeout applies between packets (heartbeat).
- CloudFront OAC in front of a function URL needs `x-amz-content-sha256` on POST bodies: fine for our browser code,
  impossible for MCP clients → the MCP server runs on its own function URL with bearer-token auth.
- S3 Vectors `QueryVectors` with filters/metadata also needs `s3vectors:GetVectors` in IAM.
- Anthropic Go SDK v2: `option.WithFederationTokenProvider` with an STS `GetWebIdentityToken` func; passing one
  credential option means no env credential is read. STS token minting needs the account-level outbound
  federation setting and a regional endpoint.

## Commands

```sh
make test | vet | build | check-linux | lambdas LAMBDAS="daily api"
bin/asig profiles | auth-check
```
