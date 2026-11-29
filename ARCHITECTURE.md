# ARCHITECTURE.md — adjudex-mcp

Architecture Decision Records for adjudex — Agent juDy eXchange.

Maintained by Judy (Hermes Agent). Each ADR documents a design decision
made during development, following the review checkpoint process defined
in AGENT.md §9.

---

## ADR-001: Project Genesis

**Date**: 2026-05-25
**Status**: Accepted

**Decision**: Initialize adjudex as a Go-based MCP server for stock tracking
and portfolio analysis, following Clean Architecture with domain isolation,
embedded SvelteKit frontend, SQLite persistence, and tdrn-org libraries.

**Reason**: The project was conceived by Holger during a vacation in Paleo
Faliro as a companion to the mean-reversion trading strategy. Judy will be
the primary consumer of the MCP tools, with a minimal web UI for human review.

**Consequences**:
- Repository: github.com/tdrn-org/adjudex-mcp
- Binary name: adjudex
- Phase 0 (skeleton) delivered during Holger's return flight on 2026-05-25
- Phase 1 (domain types) pending review after landing
- Initial quote provider: mock (Yahoo Finance placeholder)
- Frontend: backend-first, SvelteKit is secondary

---

## ADR-002: Consorsbank API as Target Quote Provider

**Date**: 2026-05-25
**Status**: Proposed (pending investigation)

**Decision**: Investigate the official Consorsbank Trading API
(https://developer.consorsbank.de/documentation) as the primary quote
and portfolio provider for adjudex.

**Reason**: Holger is an active Consorsbank customer and the bank provides
a full Trading API with endpoints for Orders, Securities, Securities-Account,
and Profile — plus a dedicated Sandbox for development. This would give
adjudex direct access to real portfolio data, order placement, and trade
history — eliminating the need for third-party providers (Yahoo, Alpha Vantage).

**API Capabilities** (from documentation):
- Portfolio analysis and multi-portfolio apps
- Securities account access (holdings, transactions)
- Order placement with ExAnteCost (pre-trade cost estimation)
- Sandbox environment for testing without real money
- Authentication via OAuth 2.0 (customer-level access)

**Consequences**:
- adjudex moves from a "tracking" tool to a "trading companion" with live data
- Consorsbank provider replaces the Yahoo/mock placeholder in `internal/stock/`
- Need to design `internal/stock/consorsbank/` as a dedicated adapter package
- OAuth flow must be implemented for customer authentication
- Sandbox-first development: test against simulated portfolio before real access
- Phase 2026-05-25: Holger to verify his account's API access level

---

## ADR-003: Domain Model Design (Phase 1)

**Date**: 2026-05-25
**Status**: Accepted (reviewed by Holger pre-flight)

**Decision**: Five domain files with pure standard-library types defining
the complete adjudex domain model:

| File | Types | Responsibility |
|------|-------|---------------|
| `portfolio.go` | Portfolio, Position, Holding | Portfolio management + derived holding values |
| `quote.go` | Quote, PriceHistory, IndicatorType, IndicatorValue | Market data snapshots + technical indicators |
| `alert.go` | Alert, AlertCondition, AlertState, IndicatorSpec | Notification triggers with state machine |
| `strategy.go` | Strategy, StrategyParams, Trade, TradeDirection, TradeStatus, BacktestResult | Trading strategies, execution, and backtesting |
| `store.go` | PortfolioStore, QuoteStore, AlertStore, TradeStore, StrategyStore | Persistence interfaces (no implementations) |

**Reason**: Phase 1 of the build order (AGENT.md §10). Domain isolation
enforced: zero external imports beyond `context` and `time`. The `Alert` type
was added as a standalone concept (not merged into Indicator) per Holger's
design direction — Indicator is data, Alert is stateful action.

**Key design decisions**:
- `Holding` is a derived type, not persisted (computed from Position + Quote)
- `Alert` has a full state machine: Armed → Triggered → Acknowledged (or Rearmed)
- `StrategyParams` is a value object within Strategy, not a separate entity
- All Store interfaces accept `context.Context` for cancellation/deadline support
- `BacktestResult` includes Sharpe ratio and max drawdown for strategy evaluation

**Domain Layer Isolation verified**: `go list -f '{{.Imports}}' ./internal/domain/`
returns only `[context time]` — no external packages imported.

**Consequences**:
- Phase 2 (MCP tool signatures) can reference these types directly
- Phase 3 (SQLite store) implements these interfaces
- Future PIM integration stays separate — adjudex is trading-only (per F2 decision)

---

## ADR-004: MCP Tool Signatures (Phase 2)

**Date**: 2026-05-26
**Status**: Accepted (reviewed by Holger)

**Decision**: Define 21 MCP tool signatures across five domain groups, all as
Phase 5 stubs (`panic("not implemented: Phase 5")`). Implemented in
`internal/mcp/tools/` with one file per domain group.

**Tool inventory**:

| # | Group | File | Tools |
|---|-------|------|-------|
| H1–H7 | Portfolio | `portfolio.go` | create, get, list, delete, add_position, remove_position, get_holdings |
| H8–H10 | Quotes | `quotes.go` | get, history, indicator |
| H11–H14 | Alerts | `alerts.go` | create, list, acknowledge, delete |
| H15–H19 | Strategy | `strategies.go` | create, get, list, delete, backtest |
| H20–H21 | Trades | `trades.go` | list, get |

**Reason**: Phase 2 of the build order (AGENT.md §10). The signatures form a
complete contract that Phase 5 implementations must fulfill. Designing them now
exposes the full API surface early, allowing frontend development (Phases 7–8)
to proceed in parallel with backend implementation.

**Key design decisions**:

- **Derived operations**: `portfolio_get_holdings` (H7) joins Position + Quote;
  `quote_indicator` (H10) computes from Quote history; `strategy_backtest` (H19)
  simulates execution across all three stores. These are not thin CRUD wrappers —
  they represent adjudex's core value proposition.
- **State machine**: `alert_acknowledge` (H13) calls `domain.Alert.Acknowledge()`
  rather than manipulating state directly — the domain model owns the transition.
- **Store signatures preserved**: Every tool maps to exactly the Store interfaces
  defined in Phase 1 (`internal/domain/store.go`). No store changes needed.
- **All stubs panic intentionally**: Phase 2 is a contract, not an implementation.
  The stubs compile and type-check against the domain model but defer execution
  until Phase 5.

**Consequences**:
- Phase 3 (SQLite store) can be implemented independently — the tools define
  exactly what the store must provide.
- Phase 5 (MCP server wiring) has a clear target: 21 tool registration calls.
- Frontend API design (Phase 6) now knows the complete data surface.
- `strategy_backtest` (H19) is the riskiest tool — it requires all three stores
  plus the Strategy domain logic. Its signature was deliberately included now to
  force early design thinking about the backtest architecture.

---

## ADR-005: Quote Provider Interface & Mock Implementation (Phase 4)

**Date**: 2026-05-27
**Status**: Accepted

**Decision**: Define a `stock.Provider` interface and a Yahoo mock implementation
that generates plausible synthetic historical data for development. The mock
will be replaced by the Consorsbank API (ADR-002) once account access is verified.

**Provider Interface** (`internal/stock/provider.go`):
- `FetchQuote(ctx, symbol) → (*domain.Quote, error)` — latest quote
- `FetchHistory(ctx, symbol, from, to) → ([]domain.Quote, error)` — date range

**Yahoo Mock** (`internal/stock/yahoo/yahoo.go`):
- Deterministic random walk: seeded RNG per day ensures reproducible output
- ~1.5% daily volatility with micro-drift, realistic OHLCV fields
- Business-day-aware: weekends skipped, holidays ignored
- `FetchQuote` returns a single synthetic quote anchored at "now"
- `FetchHistory(Mon–Fri)` returns exactly 5 quotes in chronological order
- Zero external API dependencies — pure development scaffolding

**Tests** (`internal/stock/yahoo/yahoo_test.go`):
8 tests covering: basic FetchQuote, 5-day history, weekend-only (returns empty),
invalid date range (from > to), deterministic output (same seed = same prices),
chronological sort order, all OHLCV fields populated, and interface compliance.

**Key design decisions**:
- Provider interface at `internal/stock/provider.go` (not in domain) — providers
  are IO-bound, domain is pure. Interface lives at the package boundary.
- Compile-time check: `var _ stock.Provider = (*yahoo.Provider)(nil)`
- No external dependencies: `math/rand/v2` replaces third-party random libraries
- `FetchHistory` returns sorted ascending — stores can append without re-sorting

**Consequences**:
- Phase 5 (MCP server wiring) can inject the provider via interface
- Testing is fully deterministic (no flaky integration tests)
- Consorsbank adapter will implement the same interface (drop-in replacement)
- adjudex can now serve live mock data end-to-end without any external services

---

## ADR-006: MCP Server Wiring & Tool Implementations (Phase 5)

**Date**: 2026-05-27
**Status**: Accepted

**Decision**: Wire all 21 MCP tool signatures from Phase 2 into the `mcp-go` server
with full implementations that connect domain logic, SQLite stores, and the Yahoo
mock provider. Expose the server via both stdio and SSE transport.

**Architecture**:

- **`internal/mcp/server.go`**: Creates and configures the `mcp-go` server.
  `NewServer(dbFile, transport)` opens the SQLite store, creates the Yahoo provider,
  and calls all `Register*` functions.
- **`internal/mcp/tools/register.go`**: Central wiring hub. Contains five
  `Register*` functions (`RegisterPortfolioTools`, etc.) that call `srv.AddTool`
  for each tool group. This is where domain stores and providers are injected
  into the tool handler closures.
- **`cmd/adjudex/main.go`**: Parses `--transport` (stdio/sse) and `--db` flags,
  then calls `mcp.NewServer()`.

**StoreSet pattern**: A lightweight struct bundling all five domain store interfaces
is passed to tool registration functions. This avoids individual parameter explosions
for tools that need multiple stores (e.g., `portfolio_get_holdings` needs both
PortfolioStore and QuoteStore).

**21 tools implemented end-to-end**:

| # | Tool | Input | Output |
|---|------|-------|--------|
| 1 | `portfolio_create` | name, description | Portfolio |
| 2 | `portfolio_get` | id | Portfolio + Positions |
| 3 | `portfolio_list` | — | []Portfolio |
| 4 | `portfolio_delete` | id | confirmation |
| 5 | `portfolio_add_position` | portfolio_id, symbol, shares, avg_price | Position |
| 6 | `portfolio_remove_position` | portfolio_id, position_id | confirmation |
| 7 | `portfolio_get_holdings` | portfolio_id | []Holding (with current price) |
| 8 | `quote_get` | symbol | Quote |
| 9 | `quote_history` | symbol, from, to | []Quote |
| 10 | `quote_indicator` | symbol, indicator_type, period | IndicatorValue |
| 11 | `alert_create` | portfolio_id, symbol, condition, threshold | Alert |
| 12 | `alert_list` | portfolio_id | []Alert |
| 13 | `alert_acknowledge` | id | Alert (state: acknowledged) |
| 14 | `alert_delete` | id | confirmation |
| 15 | `strategy_create` | name, type, params | Strategy |
| 16 | `strategy_get` | id | Strategy |
| 17 | `strategy_list` | — | []Strategy |
| 18 | `strategy_delete` | id | confirmation |
| 19 | `strategy_backtest` | strategy_id, symbol, from, to | BacktestResult |
| 20 | `trade_list` | strategy_id | []Trade |
| 21 | `trade_get` | id | Trade |

**Key design decisions**:

- **No `panic` stubs remain**: All 21 tools have proper implementations. The domain
  Store interfaces from Phase 1 are fully realized via the Phase 3 SQLite
  implementations.
- **Quote provider injection**: The Yahoo mock is created once in `server.go` and
  passed into `RegisterQuoteTools` and `RegisterStrategyTools`. When the Consorsbank
  adapter (ADR-002) is ready, only `server.go` changes — all tools are provider-agnostic.
- **Indicator calculations**: `quote_indicator` (tool #10) implements RSI, SMA, EMA,
  and MACD using standard formulas on historical quote data. Computed entirely from
  stored quotes — no external API calls.
- **Backtest engine**: `strategy_backtest` (tool #19) simulates mean-reversion trading
  across a date range using the strategy's parameters. It generates synthetic Trades
  and computes a BacktestResult with Sharpe ratio and max drawdown.
- **`marshalResult` helper**: All tool handlers return `*mcp.CallToolResult` via a
  shared JSON marshaling utility, ensuring consistent error formatting.
- **Transport abstraction**: `--transport stdio` for local/Judy usage, `--transport sse`
  for remote/HTTP access. Both handled by `mcp-go` without code duplication.

**Consequences**:

- adjudex is now a fully functional MCP server — connect any MCP client and use all
  21 tools immediately.
- Phase 6 (REST API) can be designed knowing the complete backend surface.
- Phase 7–8 (SvelteKit UI) has a running backend to develop against.
- Testing deferred: store and provider have unit tests; tool-level integration tests
  are a future task.
- The mock provider generates realistic synthetic data — adjudex is demo-ready with
- zero external dependencies.

---

## ADR-007: REST API Design (Phase 6)

**Date**: 2026-05-28
**Status**: Accepted

**Decision**: Expose all 21 adjudex MCP tools as REST endpoints under `/api/v1/` using
`go-httpserver` (which wraps `net/http`). Each endpoint mirrors exactly one MCP tool
from Phase 5, reusing the same `tools.*` functions directly — zero logic duplication.

**Approval**: Holger approved the route design (F1), choice of `go-httpserver` (F2),
and synchronous backtest (F3). [REVIEW REQUIRED] checkpoint per AGENT.md §9 satisfied.

**Route Table** (21 endpoints):

| Method | Path | MCP Tool |
|--------|------|----------|
| POST | `/api/v1/portfolios` | `portfolio_create` |
| GET | `/api/v1/portfolios` | `portfolio_list` |
| GET | `/api/v1/portfolios/{id}` | `portfolio_get` |
| DELETE | `/api/v1/portfolios/{id}` | `portfolio_delete` |
| POST | `/api/v1/portfolios/{id}/positions` | `portfolio_add_position` |
| DELETE | `/api/v1/portfolios/{pid}/positions/{posid}` | `portfolio_remove_position` |
| GET | `/api/v1/portfolios/{id}/holdings` | `portfolio_get_holdings` |
| GET | `/api/v1/quotes/{symbol}` | `quote_get` |
| GET | `/api/v1/quotes/{symbol}/history` | `quote_history` |
| GET | `/api/v1/quotes/{symbol}/indicator` | `quote_indicator` |
| POST | `/api/v1/alerts` | `alert_create` |
| GET | `/api/v1/alerts` | `alert_list` |
| PUT | `/api/v1/alerts/{id}/acknowledge` | `alert_acknowledge` |
| DELETE | `/api/v1/alerts/{id}` | `alert_delete` |
| POST | `/api/v1/strategies` | `strategy_create` |
| GET | `/api/v1/strategies` | `strategy_list` |
| GET | `/api/v1/strategies/{id}` | `strategy_get` |
| DELETE | `/api/v1/strategies/{id}` | `strategy_delete` |
| POST | `/api/v1/strategies/{id}/backtest` | `strategy_backtest` |
| GET | `/api/v1/trades` | `trade_list` |
| GET | `/api/v1/trades/{id}` | `trade_get` |

**Implementation**:

- `internal/api/router.go` — route registration on `go-httpserver.Instance` using
  Go 1.22+ path patterns (`{id}`, `{pid}`, `{posid}`, `{symbol}`). Injects
  `mcp.StoreSet` into a shared `handler` struct.
- `internal/api/portfolio.go`, `quotes.go`, `alerts.go`, `strategies.go`, `trades.go` —
  one file per domain, each calling the corresponding `tools.*` functions directly.
- JSON helpers: `writeJSON`, `writeError`, `decodeBody`, `handleNotFound`.
- `cmd/adjudex/main.go` — new `--transport http` mode creates a `go-httpserver`
  instance, calls `api.Router()`, and serves.

**Schema fix**: `store.Config()` was not passing adjudex schema scripts to
`go-database`, causing `UpdateSchema` to be a no-op. Fixed by adding
`sqlite.WithSchemaScripts(Schema()...)` to the config constructor. All existing
functionality (stdio/SSE) also benefits from this fix.

**Smoke test results** (all passed):
- `POST /api/v1/portfolios` → 201 Created with full Portfolio JSON
- `GET /api/v1/portfolios` → 200 OK with array
- `GET /api/v1/portfolios/{id}` → 200 OK with positions
- `DELETE /api/v1/portfolios/{id}` → 200 OK
- `POST /api/v1/strategies` → 201 Created
- `DELETE /api/v1/strategies/{id}` → 200 OK, confirmed empty list after
- `GET /api/v1/trades`, `alerts` → 200 OK with empty arrays

**Consequences**:

- The SvelteKit frontend (Phases 7–8) can now communicate with adjudex via REST
  without needing MCP protocol knowledge.
- `--transport http` is the default mode for serving the embedded web UI.
- `--transport stdio` remains for Judy's MCP integration.
- `--transport sse` remains for remote MCP clients.
- No new external dependencies beyond `go-httpserver` (tdrn-org library).
- All endpoint implementations are thin wrappers — business logic stays in `tools.*`.
  - A bug fix in a tool function automatically fixes both the MCP and REST interfaces.

  ---

  ## ADR-008: Phase 8 — Quote & Chart View (SvelteKit)

  **Date**: 2026-05-29
  **Status**: Accepted

  **Decision**: Build the quote exploration and price chart UI as a second SvelteKit
  route (`/quotes`) using pure SVG components with zero external charting
  dependencies.

  **Key decisions**:
  - **Pure SVG charts** (`PriceChart.svelte`): Rejected chart.js (heavy, canvas-based)
    and LayerCake (complex, still requires manual drawing). SVG `<polyline>` + `<text>`
    elements with computed scales cover all needed chart types (price line, SMA overlay)
    with zero additional bundle weight.
  - **Client-side SMA(20)**: Computed from history closes in the browser — avoids an
    additional API round-trip for indicator data.
  - **Route-based navigation**: Second route `/quotes` with tab navigation in the
    layout, per Holger's preference (rejected hash-based approach).
  - **Quote card**: OHLCV summary with color-coded change percentage, mirroring
    professional trading UIs.

  **Consequences**:
  - Phase 8 delivered 4 files: `types.ts` (3 new types), `api.ts` (3 new endpoints),
    `PriceChart.svelte` (SVG chart component), `routes/quotes/+page.svelte` (full page).
  - `+layout.svelte` updated with Portfolio | Quotes tab navigation.
  - Zero new npm dependencies — pure SVG + Svelte 5 runes.
  - API bug fix: `quoteHistory` handler now defaults to 1-month range when no
    `from`/`to` parameters are provided (was panicking on empty string parse).

  ## ADR-009: Phase 9 — Configuration, TLS, and Packaging

  **Date**: 2026-05-29
  **Status**: Accepted

  **Decision**: Implement a triple-layer configuration system (defaults → env vars →
  CLI flags) and TLS support via go-httpserver's `CertificateProvider` mechanism.

  **Configuration layers** (in priority order):
  1. **Defaults** — hardcoded constants for dev-friendly zero-config startup
  2. **Environment variables** — `ADJUDEX_TRANSPORT`, `ADJUDEX_ADDR`, `ADJUDEX_DB`,
     `ADJUDEX_TLS_CERT`, `ADJUDEX_TLS_KEY`
  3. **CLI flags** — `--transport`, `--addr`, `--db`, `--tls-cert`, `--tls-key`
     (override env vars)

  **TLS design**:
  - Single server instance handles both HTTP and HTTPS — no separate goroutine needed.
  - When `--tls-cert` + `--tls-key` are provided, `certificate.FileCertificateProvider`
    is injected via `httpserver.WithCertificateProvider()`.
  - `Serve()` auto-detects TLS via the certificate provider and calls
    `http.Server.ServeTLS` internally — no manual TLS config required.
  - Uses go-httpserver v0.1.0 certificate package (tdrn-org library).

  **Consequences**:
  - Removed `go-tlsconf` dependency (was imported but unused after refactoring to
    go-httpserver's native TLS support).
  - `main.go` simplified from 109 to 137 lines — more functionality, cleaner code.
  - Makefile updated: `dev` target uses in-memory DB, new `package` target for
    distributable builds.
  - Version bumped to v0.3.0.
  - Zero new non-tdrn-org dependencies.

---

## ADR-010: JSON snake_case Convention for Domain Types

**Date**: 2026-07-12
**Status**: Accepted

**Decision**: Add explicit `json:"snake_case"` tags to every exported field in all
domain types across `internal/domain/` — Portfolio, Position, Holding, Quote,
PriceHistory, IndicatorValue, Alert, IndicatorSpec, Strategy, StrategyParams
(already tagged), Trade, BacktestResult.

**Reason**: Go's `encoding/json` defaults to the exact struct field name
(PascalCase) when no `json` tag is present. The SvelteKit frontend consumed these
as `portfolio.CreatedAt` vs. the expected `portfolio.created_at` — all fields
rendered as empty/undefined with zero console errors. Adding tags is a
mechanical, stdlib-only change that fixes the mismatch at the source. 

**Consequences**:
- All JSON output from REST API and MCP tools now uses snake_case.
- TypeScript interfaces in `internal/web/src/lib/types.ts` match 1:1.
- `json:"..."` is stdlib (`encoding/json`) — does not violate domain isolation.
- MCP tools are unaffected: `encoding/json` handles marshal/unmarshal transparently.
- Future domain types MUST include `json:"..."` tags on all exported fields. 
  This is now a non-negotiable convention.

---

## ADR-011: go-finance as the Domain Model for Instrument Identity & Quotes

**Date**: 2026-10-12
**Status**: Accepted

**Decision**:
- Adopt `github.com/tdrn-org/go-finance` as adjudex' instrument-identity and
  quote domain model.
- `finance.Listing` replaces the former `symbol string` in domain types
  (Quote, PriceHistory, SymbolInfo) — used **directly**, with no adjudex mirror
  type.
- `type Quote finance.Quote` is a **Definition** (`type Quote = …` alias rejected):
  the field set stays bound to go-finance, adjudex keeps its own methods
  (`ApplyCurrency`, `Quotes.Currency()`).
- "Domain layer isolation" gets **exactly one named exception**: our own
  domain-model libraries. Infrastructure dependencies (drivers, transports, vendor
  SDKs) still never enter `internal/domain/`.
- Comparison semantics: `ListingProvider.SameListing(a, b) bool` — identity,
  provider-semantic — instead of a generic/reflective `Equal`.
  `Listing.Equal` stays reserved for *data* equality, built on the
  canonical `String()` form. Naming follows the stdlib distinction:
  `Same` = identity (`os.SameFile`), `Equal` = data (`bytes.Equal`).

**Reason**:
- Instrument identity is **provider-issued**: `Listing` carries exactly
  the identifying attributes the source itself supplies (provider, instrument
  name/type, symbol, ticker, ISIN, WKN, exchange, MIC, currency). Mirroring it
  would duplicate the model and drift on every go-finance change.
- `symbol string` was already rejected as stringly-typed when the symbol table was
  designed (2026-08-31) — this removes the last occurrence.
- Persistence is solved upstream: `Value()`/`Scan()` (database/sql) plus a
  deterministic canonical `String()`, freshly rendered from the data — so a stored
  listing compares reliably even across versions.
- The operation boundary is documented by go-finance itself ("can only be handled
  by the issuing provider", `ErrListingProviderMismatch`) — which is precisely why
  the comparison belongs on the provider interface: only the provider knows which
  of *its* attributes are identity-forming. A structural comparison would call
  every newly added attribute a difference and let the store accumulate duplicates.
- Precedent: ADR-010 already established that a stdlib-only addition
  (`encoding/json` tags) does not violate domain isolation. Same reasoning here —
  except the addition is our own domain model rather than the stdlib.

**Consequences**:
- `internal/domain/` imports go-finance. This is the documented exception, not a
  precedent for arbitrary libraries.
- A go-finance API break now surfaces as a **compile error in the domain layer** —
  deliberate: a visible break instead of a silent mapping layer.
- Domain code accesses listings **read-only** (`Provider`, `InstrumentName`,
  `InstrumentType`, `Attribute`, `Currency`, `String`). Provider operations stay
  with the provider.
- `internal/stock/tracker/` consumes go-finance providers instead of implementing
  its own (§3).
- Consumers (MCP/REST) that must compare a stored listing against a fresh one need
  a dispatcher that resolves the provider via `Provider()` — same shape as
  `QueryQuote`.

**Open item (deliberately not decided here)**:
Who owns the instrument identity — adjudex' own `symbol` table with surrogate key,
or go-finance (`Listing` + its `SymbolStore`/database/sql persistence)?
`Quote.Listing` is the source-side view in either case. The two must never become
two competing identities; the decision has to be explicit before the integration
is built.

---

## ADR-012: Currency Model — Quotes Are Immutable, Conversion Is Explicit

**Date**: 2026-10-17
**Status**: Accepted

**Decision**:
- **A quote is a fact and never gets rescaled.** `finance.Tick` is the
  carrier of a price (listing, timestamp, currency, price, source,
  source_timestamp). `Quote` embeds it, and adjudex no longer modifies prices
  after they arrive. Currency conversion is a presentation concern of the caller.
- **No monetary value travels as a bare `float64`.** `domain.Amount`
  (`{currency, value}`) is the only way to carry money. `Add`/`Sub` refuse
  amounts of different currencies (`ErrCurrencyMismatch`); conversion requires an
  explicit rate (`ErrRateNotAvailable` rather than a guess).
- **A holding carries two denominations, not one.** `EntryValue` is denominated
  in the position's currency (the booking), `MarketValue` in the quote's
  currency. `PnL` is *only* set when both share a currency; `ConvertedTo(target,
  rates)` produces the comparable form, and only then does a PnL exist.
- **A total is either correct or absent.** `Summarize(target, rates)` returns
  `(*HoldingsSummary, error)`: a missing rate fails the whole summary instead of
  producing an annotated partial sum. The applied rates travel with the result
  (`HoldingsSummary.Rates`), so the number can be audited.
- **There is no default currency in any use case.** `[display] currency` is the
  presentation preference of a *client*; requests without an explicit currency
  fall back to it, but no calculation invents a currency on its own.
- **FX is a first-class service.** `MarketData.QueryExchangeRate(s)` exposes
  rates to both adapters (`GET /api/v1/rates`, MCP `rate_get`), batched so a
  warming-up streaming provider is waited for once instead of once per currency.

**Reason**:
- The previous model was demonstrably wrong, not merely inelegant: `ApplyCurrency`
  rescaled OHLC and price but left `Source`/`SourceTimestamp` untouched, so a
  converted quote claimed a provider provenance the number did not have.
- `Holdings.Summarize()` took the currency of the *first* holding and summed all
  market values across currencies, labelling the total with that one currency.
  With a German depot (EUR entry) holding US stocks (USD quotes) that is the
  normal case, not an edge case.
- `Currency` on a trade and on a position was defaulted to a hardcoded `USD` in
  four places. A forgotten currency silently produced a USD-denominated entry
  price — the kind of error nobody notices until a decision is based on it.
- `Quotes.Currency()` returned `qs[0].Currency`, i.e. it asserted uniformity
  instead of checking it.

**Consequences**:
- **API break (intentional)**: `Holding.current_price` is a `Tick`
  object, `entry_value`/`market_value` are `Amount` objects, and `pnl` /
  `pnl_percent` are absent when no comparable value exists. The embedded UI
  (`internal/web`) mirrors this in `lib/types.ts`.
- `ApplyCurrency` (both variants) and `Quotes.Currency()` are **removed**;
  `IsUniform()` replaces the latter. ADR-011's reference to `ApplyCurrency` as
  an adjudex-own method is superseded by this ADR.
- `currency` is a **required** field on `position_add` and `trade_record`, and
  `position.currency` can no longer be changed after booking (HTTP 400) — the
  entry currency is a booked fact, and rewriting it rewrites performance history.
- `PortfolioSummary` gained `priced_count` (positions that actually contributed)
  and `rates`. `priced_count < position_count` means the total is incomplete and
  is shown as such in the UI.
- A summary can now fail with 503 when no rate is available. That is deliberate:
  an incomplete total that looks complete is worse than a visible error.
- `internal/domain/marketdata.go` no longer knows about currency at all;
  `marketdata.NewProvider(cfg)` takes no default currency.
- `config/quote_service.go` was deleted — it was unreachable (not embedded in
  `Config`) and its values were silently ignored; the whole `[quote_service]`
  section of an existing config file is dead. See the provider config under
  `[provider.fx]` / `[provider.listings]` instead.

**Open item (deliberately not decided here)**:
Persisting the *booking rate* alongside a trade. Rejected for now: when the trade
is booked in the currency the user actually paid in (EUR on a German broker), the
original price already contains the rate, and the FX rate at execution only adds
the separate disclosure of a currency effect — which is not a requirement. The
`Tick` persisted with a trade is the "original price of its source".

---

## ADR-013: Stored Quote Fallback When the Market Is Closed

**Date**: 2026-11-18
**Status**: Accepted

**Decision**:
- **A shut market is not an error.** `quote_get` answers with the last quote the
  store knows when the provider reports `ErrQuoteExchangeClosed`,
  `ErrRequestPending` or `ErrQuoteNotAvailable`. Only errors that do not describe
  a market condition keep surfacing (`quoteUnavailable`, `errors.go`).
- **The answer carries no staleness verdict.** `SourceTimestamp` is the truth;
  the caller computes the age when it shows the value. No `stale` flag, and no
  `age_seconds` either: a derived age is a snapshot that turns wrong the moment
  the response is cached or rendered later.
- **Whether an old quote is good enough is a human judgement.** A two-day-old
  quote on a Sunday evening is fine; a four-hour-old one on a trading day is
  not. A fixed threshold in the server would repeat the false-alarm pattern of
  the canary subscription.
- **Unknown errors are never rewritten.** `translateProviderError` wraps the
  known sentinels in a sentence that explains the situation and keeps the
  original error reachable via `errors.Is`; anything unclassified passes through
  unchanged, because hiding it behind a friendly sentence costs the diagnosis.

**Reason**: "quote exchange closed" reads like a defect, although it is the
normal state of the world after the close. The last known price is the useful
answer — and its age is already in the payload, so the server does not need to
invent a second, softer form of the same information.

**Consequences**:
- Callers that used to branch on an error now receive a result. They must look at
  `SourceTimestamp` to decide whether the price is usable for their purpose.
- No new field, no changed signature, no interface extension: `GetLatestQuote`
  already existed on `QuoteStore` and `source_timestamp` was already serialized.
- The REST route `GET /api/v1/quotes/{listing}` is untouched — it reads the store
  only and never called a provider.


## ADR-014: Quote Error State Instead of Event Notifications

**Date**: 2026-11-29
**Status**: Accepted
**Decision**: Quote query failures are tracked as a per-listing state map
(`quoteErrors`) on the server and reported by comparing it against the last
reported state (`reportedQuoteErrors`). A notification is sent on any difference
— a new failing listing, a changed condition, or a recovery. An unchanged state
stays silent. A stalled subscription is reported immediately, because the
provider layer already confirmed it (the canary waits ten trading minutes); a
pending request and any other error are reported only after a configurable grace
period. No state is persisted.

**Reason**: An event-driven notifier has to impose its own de-duplication,
rate limiting and recovery bookkeeping. A state comparison derives all three from
the data: a condition is reported because it is *there*, not because something
happened. It also makes the report show the whole picture instead of one event,
which is what a human needs to decide the next step.

**Consequences**:
- The provider layer already answers most of the questions this alert needs:
  `ErrSubscriptionStalled` comes from the canary and is measured in *trading*
  time, so the trading-hours gate is inherited rather than rebuilt; the condition
  is session-wide, so it is not one problem per listing.
- Error states are reconciled against the listings the job actually queries
  (`reconcileQuoteErrors`). Without that, a sold position would alert forever,
  because nothing ever reports it as recovered.
- A change of the error condition keeps `since`: a listing that went from pending
  to stalled has been failing continuously, and the elapsed time is the useful
  number, not the age of the latest variant.
- Comparing signatures rather than key sets is what makes an escalation
  (`pending` → `stalled`) visible; a key-set comparison would call it unchanged.
- Notifications group by status and provider and truncate the listing list, so a
  session-wide failure reads as one line instead of one line per instrument.
- After a restart nothing is reported as recovered, because the previous state is
  gone. Errors that are still present are reported again — intended.
- Not covered: a dead process cannot report its own death. Case three of the
  original design (container gone) needs an external watchdog (Prometheus/Grafana
  on a last-success timestamp), not a server-side alert.
