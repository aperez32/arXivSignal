# arXivSignal

arXivSignal turns the daily stream of new arXiv papers, US patents and SEC Form D funding filings into a compact, evolving
**state of each research field**, then publishes it as a public observatory of figures, a chat with
sentence-level citations, and an MCP server that any model can query.

> **Status:** early build (milestone M0, scaffold). Nothing is deployed yet.

## How it works

```
sources ──▶ normalize ──▶ filter layer ─────────────────────────▶ embed ──▶ S3 Vectors (hybrid search)
arXiv       one schema    1 rules · CPC codes · categories          │
USPTO XML   dedupe        2 similarity to interest profiles          ▼
SEC Form D                3 Claude Haiku screen            streaming clusters ─▶ cluster digests ─▶ FIELD STATE
                                                           new · growing ·        (Haiku)            (Opus, thinking,
                                                           converging                                 bounded, versioned)
                                                                                                         │
                                                                    observatory JSON · digest email · chat · MCP
```

The core problem is **state compression**: thousands of signals a day go in, and the output is one bounded, versioned
document per field (themes, players, momentum, open questions, what changed) that is edited each day rather than
rewritten. Code computes the numbers (growth, novelty, convergence across papers, patents and funding); the model
interprets them, and every claim links back to its evidence. A probe-question eval measures how much a state retains
compared with full retrieval over the raw signals.

## Stack

- **Go** on AWS Lambda (arm64, `provided.al2023`), deployed with **Terraform**
- **Amazon S3 Vectors** (hybrid keyword + vector search), **Bedrock** embeddings
- **Claude** via the Anthropic Go SDK, authenticated with workload identity federation (no API key stored anywhere)
- **assistant-ui** chat inside a static Vite + React site on S3 and CloudFront
- Official **MCP Go SDK** for the MCP server

## Development

```sh
make test          # unit tests, fully offline
make build         # bin/asig, the local CLI
make check-linux   # proves everything cross-compiles for Lambda without cgo
bin/asig profiles  # the fields being tracked (config.toml)
bin/asig auth-check  # one tiny Claude call to prove credentials work
```

Locally the Anthropic SDK uses `ANTHROPIC_API_KEY` or an `ant auth login` profile. On AWS it uses federation
(`ASIG_WIF=aws`; see `internal/claude`).

### Environment

| Variable | Used for |
|---|---|
| `SEC_USER_AGENT` | Required by SEC EDGAR's fair-access policy: a name and contact address, e.g. `arXivSignal you@example.com`. Never committed. |
| `ASIG_WIF`, `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID` | Keyless Claude auth on AWS |

## Data sources and their terms

- **arXiv** metadata is CC0. Requests follow arXiv's API terms: at most one every 3 seconds, one connection at a time.
- **USPTO** weekly full-text bulk files (the PatentsView API was retired in March 2026).
- **SEC EDGAR** Form D filings, at most 10 requests per second with a declared User-Agent.
