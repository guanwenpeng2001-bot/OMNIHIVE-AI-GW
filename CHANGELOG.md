# Changelog

This project follows the [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## Unreleased

### Fixed

- Apply explicit Anthropic cache-creation 5m/1h zeros when merging usage on Chat Completions and Responses conversion, matching native Messages passthrough.
- Keep Gemini image-output tokens when a later SSE usage frame omits IMAGE details, including buffered Chat Completions and Messages conversion.
- Emit a Chat Completions stream terminal after heartbeat-only failover exhaustion, and write stream-aware errors once SSE wait pings have started.
- Skip non-forwardable Gemini-group accounts on native `/v1beta` generateContent, matching Chat Completions, Responses, and Messages.
- Arm Antigravity single-account 503 retry on Chat Completions and Responses, matching Messages and native Gemini.
- Keep Responses HTTPS images, object-form `image_url` parts, inline documents, tool-result images, and Gemini thought-signature replay on the Gemini bridge.

## 0.3.71 - 2027-01-02

### Fixed

- Copy upstream `Retry-After` onto Messages and native Gemini responses when account failover is exhausted on HTTP 429.
- Skip non-forwardable Gemini-group accounts on Responses and Messages, matching Chat Completions, and bind sticky sessions only after that check.
- Pass sticky session identity into Antigravity Chat Completions, Responses, and Anthropic Messages retry loops so rate-limit failover can clear the bound account.
- Preserve Gemini and Antigravity tool-argument integers larger than 2^53 on buffered and streamed response conversion.
- Keep Chat Completions audio and predicted-output token details when converting usage to Responses.

## 0.3.70 - 2027-01-01

### Fixed

- Forward mixed-scheduling Antigravity OAuth accounts on Gemini-group Chat Completions instead of skipping them before the Antigravity compat path.
- Honor `MaxAccountSwitchesGemini` on `/v1/responses`, and snapshot that Gemini switch budget on Chat Completions and Responses request plans.
- Keep Gemini signature-only thinking parts and generated images on Messages and Responses instead of rejecting the turn as an unsupported text-bridge part.
- Preserve Antigravity `fileData` image URIs on streamed and buffered Messages conversion.
- Treat Cursor relay `response.done` and Chat Completions `finish_reason` as successful stream terminals even when `[DONE]` is omitted.

## 0.3.69 - 2027-01-01

### Fixed

- Keep Antigravity Claude `tool_choice`, client `stop_sequences`, URL images/documents, and large tool-argument integers on the Gemini conversion path.
- Preserve Messages-to-Gemini tool-argument integers larger than 2^53 instead of rounding them through IEEE floats.
- Namespace Gemini sticky sessions on `/v1/responses`, matching Chat Completions and Messages, and carry composite affinity TTLs into post-admission sticky binds.
- Fail over Anthropic Chat Completions and Responses conversion streams that break before any client-visible model output or observed usage.
- Count image-output and 5m/1h cache-creation tokens as observed usage when deciding whether a failed Chat Completions or Responses attempt should settle.

## 0.3.68 - 2027-01-01

### Fixed

- Keep Responses `custom_tool_call` items on buffered Chat Completions and Anthropic conversion, recover snapshot-only custom tool input on Messages streams, and replay unlowered custom tool history on Anthropic requests.
- Keep Chat Completions `refusal` text and `finish_reason=content_filter` on Responses and Messages conversion, including streamed refusal deltas.
- Enforce account wait-queue `MaxWaiting` on Chat Completions and Responses, matching Messages.
- Bill Chat Completions and Responses sticky-session failovers as cache reads, matching Messages.
- Release Anthropic session slots and keep Responses failover available when a stream fails before any observed usage.

## 0.3.67 - 2027-01-01

### Fixed

- Lower Codex custom tools on Antigravity Responses requests and restore `custom_tool_call` items on the way back.
- Keep Gemini Chat Completions image outputs on streamed replies, including `fileData` URIs that buffered conversion previously dropped.
- Keep Responses tool-output HTTPS images, object-form `image_url` parts, and `input_file` documents on Anthropic conversion.
- Release Anthropic OAuth session slots after failed Chat Completions and Responses attempts, including wait and intercept aborts on Messages.
- Bind Chat Completions and Responses sticky sessions after a concurrency wait, matching Messages.

## 0.3.66 - 2027-01-01

### Fixed

- Keep Anthropic URL images and document attachments on Responses, Chat Completions, and Gemini conversion instead of dropping them into text-only turns.
- Keep Responses HTTPS `input_image` URLs on Anthropic conversion instead of dropping the image.
- Map Responses `text.format` JSON Schema onto Anthropic `output_config.format`.
- Keep Responses `input_file` parts on Chat Completions conversion, and lift Chat Completions tool-result images onto a following Responses user turn.
- Keep Anthropic `tool_result.is_error` visible on Responses and Chat Completions conversion so failed tools are not treated as successful output.

## 0.3.65 - 2027-01-01

### Fixed

- Keep Chat Completions `developer` messages as Responses `developer` turns instead of demoting them to user input.
- Pair legacy Chat Completions `function_call` history with matching `function_call_output` IDs on Responses conversion.
- Flatten nested Chat Completions `tool_choice` objects to the Responses `{type,name}` shape.
- Keep streamed Chat Completions tool calls that omit `index` as separate Responses and Messages tool items.

## 0.3.64 - 2027-01-01

### Fixed

- Keep Chat Completions `input_audio` on Responses conversion, including Gemini document bridging, instead of dropping the audio into an empty user turn.
- Keep an HTTP sticky session bound when a WebSocket probe cannot use that account, instead of clearing the binding on transport mismatch.
- Honor OpenAI `*_responses_websockets_v2_mode` when deciding whether upstream Responses WebSocket v2 is enabled.
- Clamp DeepSeek Chat Completions `temperature` into `[0, 1.99]` so values `>= 2` are not rejected upstream.
- Replay missing Gemini thought signatures on AI Studio Chat Completions tool calls so later turns are not rejected with HTTP 400.

## 0.3.63 - 2027-01-01

### Fixed

- Surface Gemini HTTP 200 error envelopes on Messages and Responses instead of a generic 502, including streamed failures.
- Keep Anthropic stream `error` events visible on Chat Completions and Responses conversion paths instead of synthesizing a successful stop.
- Reject a failed Responses payload on Cursor Chat Completions relay instead of converting it into an empty successful reply.
- Price Gemini 4 Helium and `-minimal`/`-max` thinking-tier IDs from the matching base model card.

## 0.3.62 - 2027-01-01

### Fixed

- Rebuild an empty Responses `response.completed.output` on the streaming passthrough path from earlier `output_item.done` items, matching the standard stream handler.
- Keep an expired ChatGPT OAuth 429 retry window closed when the 429 cooldown is off, instead of starting a new two-minute same-account retry loop.
- Recover Gemini input tokens from `totalTokenCount` when `promptTokenCount` is 0, including Antigravity usage mapping.
- Surface the upstream 400 reason on OpenAI `/v1/messages/count_tokens` and `/v1/responses/input_tokens` instead of a generic `Upstream request failed`.

## 0.3.61 - 2026-12-31

### Fixed

- Surface Gemini HTTP 200 error envelopes on Chat Completions instead of an empty successful reply, including streamed failures.
- Keep Chat Completions `stop` sequences on Anthropic, Gemini, Antigravity, and Cursor conversion paths.
- Honor `parallel_tool_calls=false` and Anthropic `disable_parallel_tool_use` across Responses and Messages conversion.

## 0.3.60 - 2026-12-31

### Fixed

- Fail over first-turn OpenAI Responses WebSocket dials on 5xx, auth, unsupported-handshake, and network errors, not only HTTP 429.
- Keep ModeRouterV2 from selecting ForceHTTP or zero-concurrency accounts for WebSocket ingress.
- Declare client `web_search` functions and `type=custom` tools that carry a top-level `input_schema` on Antigravity and Gemini Messages.
- Keep Gemini/Antigravity search sources from every stream chunk instead of only the first grounding list.

## 0.3.59 - 2026-12-31

### Fixed

- Flatten Chat Completions nested `tools` and `tool_choice` on native `/v1/responses` requests so OpenAI, Anthropic, and Gemini upstreams receive the tool name.
- Return HTTP 404 `model_not_found` when channel model restrictions leave no eligible account, instead of a retryable 503.
- Keep non-rate-limit model cooldowns, such as upstream model-not-found, from being reported as HTTP 429.
- Treat a client close before the first Responses WebSocket message as a normal disconnect instead of a policy violation.

## 0.3.58 - 2026-12-31

### Fixed

- Include `base_instructions` in generated Codex model catalogs so older Codex clients can load the list.
- Release the finished request context from idle pooled OpenAI WebSocket connections after each write.
- Keep Grok context-window refusals visible on Messages, Chat Completions, and Responses instead of a generic upstream 400.
- Send only `images` for multipart Grok image edits with more than one source, matching xAI's mutually exclusive fields.

## 0.3.57 - 2026-12-31

### Fixed

- Keep Claude OAuth account fingerprints on Claude Code identities so a first request from curl or another SDK no longer persists that client's User-Agent and Stainless headers.
- Fail over Chat Completions and Messages streams that break before any client-visible model output, matching the buffered Chat Completions read-error path.
- Treat Antigravity Gemini thinking-tier replies, including Helium `gemini-4-helium` modelVersion values, as the same model for usage mismatch auditing.
- Count completed image outputs even when the payload echoes `partial_images` or mentions `partial_image` in a revised prompt.

## 0.3.56 - 2026-12-31

### Fixed

- Strip emulated web-search history and Gemini/Antigravity `tool_use` signatures before Anthropic `count_tokens` and Bedrock requests, matching `/v1/messages`.
- Keep Gemini and Antigravity generation on the HTTP/2 long-stream transport so silent requests are not killed by TCP keepalive timeouts.
- Surface an upstream Chat Completions stream `error` object as that failure instead of a later truncated-stream error.

## 0.3.55 - 2026-12-31

### Fixed

- Strip the Claude Code `[1m]` model suffix on OpenAI-compatible `/v1/messages` so leaked long-context selectors no longer miss mappings or fail upstream.
- Keep Responses refusal explanations on Chat Completions `refusal` fields and Messages `stop_reason=refusal`, including streamed snapshot-only refusals.
- Preserve known upstream HTTP 400 error codes on Messages responses, such as `unsupported_parameter` and `invalid_function_parameters`.
- Count Gemini `fileData` image outputs and treat mirrored `inlineData`/`fileData` parts as one billable image.

## 0.3.54 - 2026-12-31

### Fixed

- Normalize Responses Lite payloads on Chat Completions and Messages conversion so Codex OAuth requests with `X-OpenAI-Internal-Codex-Responses-Lite` no longer fail upstream with HTTP 400.
- Keep observed Gemini `usageMetadata` when a native `/v1beta` stream or collector stops early, matching Messages and Chat Completions incomplete-usage settlement.
- Send failed Anthropic `tool_result` blocks to Gemini models under `functionResponse.response.error`, while Claude Antigravity models keep `result`.
- Treat empty SSE `data:` frames as heartbeats so a keepalive-only attempt can still fail over.

## 0.3.53 - 2026-12-31

### Fixed

- Map Anthropic SSE `rate_limit_error` and `authentication_error` frames to 429 and 401, and apply the same account cooldown used for HTTP failures.
- Keep Gemini `functionCall.thoughtSignature` on Messages `tool_use` blocks, including streamed replies, so the next turn can round-trip the original signature.
- Preserve Anthropic thinking signatures as Responses `encrypted_content` on both buffered and streamed replies.
- Cool down Gemini accounts after HTTP 503 overload responses, and persist 529 overload cooldowns even if the client disconnects.

## 0.3.52 - 2026-12-30

### Fixed

- Keep the account model catalog advisory lock held until Apply finishes, even if the request is cancelled, so a retry is not rejected as a catalog conflict.
- Keep Gemini thought parts out of Chat Completions `content` and emit them as `reasoning_content`, including streamed replies.
- Map Gemini and Antigravity content-filter finish reasons to Anthropic `refusal` and Chat Completions `content_filter`, and fail empty `MALFORMED_FUNCTION_CALL` replies instead of reporting a successful stop.
- Honor upstream `Retry-After` and OpenAI `x-ratelimit-reset-*` headers when cooling down a rate-limited account, including Gemini API-key 429s that previously waited until the daily reset.

## 0.3.51 - 2026-12-30

### Fixed

- Keep native Gemini failover available after heartbeat-only stream bytes, and emit a Google SSE error instead of a second JSON body when the stream has already started.
- Snapshot OpenAI Chat Completions and Messages writer size without heartbeat bytes so a later stream error still reaches the client after a keepalive-only attempt.
- Normalize failed-attempt TPM usage with the same cache-read and cache-write aliases as billing, including Gemini `usageMetadata` and overlapping OpenAI cache counters.

## 0.3.50 - 2026-12-30

### Fixed

- Keep Chat Completions failover available after heartbeat-only stream bytes, matching Messages and Responses.
- Close the previous upstream response before an OpenAI compact model fallback retry so the connection is released immediately.
- Apply the OpenAI OAuth 429 switch limit only after an account switch, and clear sticky affinity when that limit ends the request.
- Lock a key-budget reservation before publishing its pending settlement receipt so expiry cannot reclaim the hold first.

## 0.3.49 - 2026-12-30

### Fixed

- Prefer Antigravity over Cursor in the default relay priority so Gemini 4 and Claude requests use the working Antigravity account first.
- Reuse an already parsed Messages body on later account attempts and skip a second JSON scan when Bedrock compatibility leaves the body unchanged.
- Bound queued SSE lines by byte size on Anthropic passthrough, OpenAI Messages, Responses, and Antigravity streams so a slow client cannot retain unbounded upstream output.
- Hash token-admission fingerprints without copying the outbound request body.

## 0.3.48 - 2026-12-29

### Fixed

- Restart a Grok authorization after a failed code exchange. Clear the consumed link and callback, block duplicate exchanges, and ask the administrator to generate a new grant.
- Check the public xAI discovery endpoint over the selected outbound connection before authorization. Keep the link usable when the check fails and report a direct or selected-route network error if the exchange cannot connect.
- Treat Grok spending-limit and credit denials as recoverable even when xAI also reports access denied.

## 0.3.47 - 2026-12-28

### Fixed

- Retry Cursor model discovery after a temporary catalog failure. Preserve rate limits, refresh a rejected session once and report unavailable catalogs consistently across API formats.
- Emit a single rate-limit error when a Chat Completions stream has sent only a heartbeat. Share error mapping across five gateway entry points.
- Ask clients to stop retrying the same gateway after consecutive connection failures confirm that the request was never sent. Keep eligible replacement routes available.
- Send a project-scoped conversation ID to Command Code for Chat Completions, Responses and Messages.
- Restore copyable model visibility queries for catalog entries that require a project key and lack inference examples.
- Find failed requests by their requested model and status, including 422. Keep the latest results visible when filters change quickly.

## 0.3.46 - 2026-12-28

### Fixed

- Keep model ownership stable during account cooldowns. Apply the selected route's model, region and provider consistently in the catalog and before dispatch.
- Resolve Sonnet 4 and 4.5 picker names and preserve explicit thinking, speed and effort limits across separate variant rows.
- Release token reservations after proven connection failures. Send a retry warning to clients when an earlier submission may have reached the provider.
- Preserve complete usage evidence already queued at Anthropic stream cancellation for review.
- Load group capacity without copying the full model catalog for every membership.
- Match quickstart examples to the model's actions and protocols and clarify when project key permissions determine access.

## 0.3.45 - 2026-12-28

### Fixed

- Keep the admin usage list stable as new requests arrive. Page changes reuse the current ID boundary. Refreshing, filtering, or sorting loads a new boundary.
- Attribute missing prices and budget checks to the gateway or the request. When a fallback fails a local check, keep the upstream failure the client received and retain each attempt in order.

## 0.3.44 - 2026-12-28

### Fixed

- Return HTTP 422 when Antigravity has no price for a model. Skip retries on that platform and keep eligible composite alternatives available.
- Preserve access, budget, and dispatch errors during retries and protocol conversion. Exclude local rejections from account health metrics.
- Send one protocol-specific error when a token limit interrupts a stream. Return the original error status for image, search, and embedding requests rejected before dispatch.
- Stop a rejected WebSocket turn without replaying a completed turn or sending a second error to the client.

## 0.3.43 - 2026-12-27

### Fixed

- Recheck composite requests against the public model and requested alias before each dispatch. Apply current exclusions to the selected target and final wire model, including after fallback.
- Return a permission error when access is revoked before sending. Preserve a single terminal event for streams that already started and avoid retrying the denied request on another account.
- Skip interrupted-usage review when all attempts were rejected before generation. Retain existing usage and attribute uncertain streams to the last account that could have produced output.
- Close a Responses WebSocket with a policy error if access is revoked before the next turn. Keep healthy pooled connections available and avoid a second dispatch check on a different connection.

## 0.3.42 - 2026-12-27

### Fixed

- Stop loading the home catalog when visitors leave the page. Reuse complete summaries for the sample request and fetch missing details only when needed.
- Load composite model routes in one batch for visible groups. Skip account metadata when listing public memberships and avoid calculating display prices before the price book applies current rates.
- Skip publication when a catalog read is canceled. Keep authorization, current pricing and the final catalog revision check on each read.

## 0.3.41 - 2026-12-27

### Fixed

- Report Antigravity output limits with observed usage. Include late usage in Chat, Responses and Messages before the stream ends. Preserve retries for empty streams.
- Keep the active pricing table in sync with downloaded prices when the cache directory contains an older read-only hash file.
- Reduce duplicate work when the home page and model catalog load together. Reuse account details and channel selections within each catalog read.
- Identify the provider for public prices, including partial rates. Explain how API key groups and routing affect the actual rate.

## 0.3.40 - 2026-12-27

### Fixed

- Preserve manual composite routes, legacy names used by restricted keys and saved target settings during catalog refresh. Apply alias exclusions consistently during dispatch and model lookup.
- Release budget reservations for confirmed WorkBuddy rejections. Keep incomplete responses and observed usage available for settlement review.
- Preserve active Redis waiters during startup. Cancel stalled HTTP/2 uploads per stream and honor shutdown during the disconnect grace period.
- Use exact prices before base rates for registered Gemini tiers. Record the upstream response model on both native Anthropic conversion paths.
- Preserve saved model and pricing filters, empty free-model selections, and user data inside tool arguments and schema literals.
- Identify Amazon Nova and Titan models in the catalog and show the low-traffic notice only when request samples are insufficient.

### Changed

- Share media handling, OAuth session storage, WebSocket expiry, quota forms and repository adapters. Remove unused payment and export components.

## 0.3.39 - 2026-12-26

### Fixed

- Gate Antigravity composite targets on the account's live CLI catalog, resolving bare Gemini 4 family names to their tiered wire id, so the vendor sync no longer emits targets for model IDs the daily endpoint does not serve (empty-stream 502s and repeated account temp-unscheduling).
- Command Code 403 MODEL_NOT_IN_PLAN / UPGRADE_REQUIRED now fails over to the next composite target instead of returning 403 to the client.
- Scope multi-instance startup concurrency cleanup to expired-heartbeat prefixes and preserve the shared wait key while waiters remain; pass the user's configured concurrency to realtime handlers instead of a hardcoded 1.

### Added

- Per-model descriptions in the model plaza (curated text for flagship families, a generated factual fallback for the rest).

## 0.3.38 - 2026-12-26

### Added

- Antigravity CLI compatibility: register Gemini 4 tiered models (gemini-4-neon/carbon/hydrogen/helium) with bare-family aliases, resolve tiered model pricing from the base catalog entry, and bind the family to the gemini tariff.

### Fixed

- Preserve the passback-required thinking-effort fallback so Kimi/GLM/MiniMax keep their high default while DeepSeek derives a level from the thinking budget.

## 0.3.37 - 2026-12-26

### Fixed

- Antigravity CLI compatibility now sends the consumer project selector (`aicode-consumers`), `x-aicode-account-track: consumer` and the full `antigravity/cli` user agent, so model discovery returns the CLI catalog including tiered Gemini 4 models and generation accepts them.
- Derive `reasoning_effort` from Anthropic `thinking.budget_tokens` on native `/v1/messages` requests that omit `output_config.effort`, restoring the effort column for DeepSeek Flash traffic.

## 0.3.36 - 2026-12-26

### Added

- Opt-in Antigravity CLI compatibility (`ANTIGRAVITY_CLI_COMPAT=true`): uses the Antigravity CLI client identity and queries the daily endpoint first for available models, preparing support for CLI-offered tiered Gemini 4 models.

## 0.3.35 - 2026-12-25

### Added

- Cursor accounts accept inline base64 PNG/JPEG/GIF/WebP user images (Chat Completions, Responses and Anthropic messages) and encode them in the AgentService Run via `selected_images`. Remote image URLs and non-image media still fail over to another platform.

## 0.3.34 - 2026-12-25

### Fixed

- Account rate-limit, overload and temporary-unschedulable timestamps no longer advance the model catalog generation, so an upstream 429 no longer invalidates model caches mid-resolution (migration 345). Catalog, model-requirement and "visible model catalog changed" 503s drop accordingly.
- Map unsupported reasoning efforts (`none`, `minimal`) to Command Code's wire enum (`off`) at the outbound boundary, fixing `Invalid option: expected one of "off"|"low"|...` rejections on Kimi models while keeping the canonical effort for billing.
- Raise the default per-user concurrency limit from 5 to 30.

## 0.3.33 - 2026-12-25

### Fixed

- Fail media requests over to another platform instead of returning `cursor: only text content is supported` when the composite route has an alternate platform, and route Antigravity consumer accounts (Free/Plus/Pro/Ultra) to the daily-host endpoint so their unused quota is served.
- Record the upstream response model on the protocol-conversion and native Anthropic chat-completions/responses paths, so the usage log no longer shows an empty upstream model.
- Keep a conversation on the composite target that is already serving it after a failover, instead of jumping back to the head of the declared order and re-reading the whole context.

## 0.3.32 - 2026-12-24

### Fixed

- Let a composite request fail over to a costlier paid target after re-running its balance check, instead of rejecting it with `API_KEY_BUDGET_UNAVAILABLE` before anything reached the upstream. This blocked Claude requests that failed over to the Anthropic account.

## 0.3.31 - 2026-12-24

### Fixed

- Persist the OAuth 401 account cooldown with a detached, time-bounded context so the write no longer fails after the request transaction has already been committed or rolled back.

## 0.3.30 - 2026-12-23

### Fixed

- Fail request-body decompression with `MaxBytesError` when the 64 MiB decoded limit is exceeded instead of silently truncating, support brotli request bodies, and cap zstd decoder windows at 8 MiB.
- Detect duplicate/conflicting `model` and `session` routing fields across nested JSON objects and arrays (case-folded and after escape decoding) while excluding freeform tool/schema payloads and preserving existing WebSocket pass-through behavior for non-routing fields.
- Remove dead sticky-session cache/account lookups from composite target resolution; declared `ordered_targets` order remains authoritative without extra Redis/repository reads.
- Omit internal `account_id` from user-facing usage log responses while retaining it for administrators.
- Raise the transitive `es-toolkit` override to clear GHSA-mc5p-3gj7-h877 and run full CI for `release/**` branches.

## 0.3.29 - 2026-12-23

### Fixed

- Normalize the Claude Code identity preamble in WorkBuddy system prompts before forwarding so WorkBuddy no longer rejects Claude Code harness requests with provider code 11128 and falls back to Command Code despite being the declared first target.

## 0.3.28 - 2026-12-23

### Fixed

- Drain in-flight non-stream text generations for up to 180 seconds after a client disconnects so provider usage can still settle, while keeping handler cancellation, failover, server-drain and internal cancellation semantics intact and recording a review when the drain window expires.
- Bound ingress request-body memory with a process-wide progressive reservation budget, return retryable 503 overload responses when the budget is exhausted, and cap declared oversized bodies with 413.
- Bound SSE scanner queues by byte weight, hold queue reservations until each event is dispatched, and reject multi-line SSE events that exceed explicit line or byte limits.
- Respect declared composite route target order for provider selection: sticky-session affinity no longer promotes a later-declared provider target ahead of the configured priority, so administrators can rank WorkBuddy, Command Code or any provider per model/group.

## 0.3.27 - 2026-12-22

### Fixed

- Lower tool-level `cache_control` breakpoints before Anthropic Messages requests are converted to Chat Completions or Cursor, so Claude Code harnesses using Command Code and Cursor models no longer fail with HTTP 400 `tools[0].cache_control: cache control is unavailable`; native Anthropic message/system caching capability handling is unchanged.

## 0.3.26 - 2026-12-22

### Added

- Support manual WorkBuddy OAuth credential drafts in the admin credential-draft validation flow and CreateAccountModal, keeping secrets out of API responses.

### Fixed

- Keep server-drain cancellations out of GatewayRequestPlan.Cancel in handler and playground lifecycles so `gateway_executions.canceled` stays false and status rollups classify shutdown interruptions as server-side draining rather than `client_cancellation`.
- Emit retryable drain responses for OpenAI/Codex model-list endpoints, Kimi search, and Responses WebSocket sessions (TryAgainLater close frame) instead of empty statuses or silent closes.
- Apply the route-aware cooldown guard to OAuth token refresh retry exhaustion so bare connection-refused failures on default-egress direct accounts do not write a 10-minute temp-unschedulable lock.
- Remove single-upstream passive health eviction from the deployment Caddyfile so legitimate upstream 502/503 responses cannot blackhole the only backend for 30 seconds; tighten active `/ready` checks.
- Lower Codex Responses client tools (`custom`, `namespace`, `web_search`) through the shared reversible bridge for Cursor and Command Code native Responses paths so Codex CLI requests succeed instead of failing with unsupported-tool errors, restoring custom/namespace tool-call shapes on the response path.

## 0.3.25 - 2026-12-22

### Fixed

- Return retryable `503 server_draining` with `Retry-After: 3` instead of client-closed 499 when graceful shutdown cancels in-flight requests across middleware, action dispatch, failure loops, antigravity bridges, readiness checks, and concurrency admission; keep `GET`/`HEAD` `/health` and `/ready` probes exempt from drain rejection.
- Stop writing 10-minute account cooldowns for bare `connection refused` transport failures on default-egress direct accounts, while still evicting proxy-scoped failures, DNS NXDOMAIN, managed proxies, and custom relay base URLs.
- Allow composite routes that start on a free lane to fail over to explicitly configured paid targets after balance admission when no active period budget or project hold exists, while preserving the guard for budgeted keys and active project holds.
- Align deploy default release tags (`docker-deploy.sh`, Compose defaults, README) with the repository VERSION and add the parse5 high-advisory audit exception.

## 0.3.24 - 2026-12-21

### Added

- Propagate stable, tenant-isolated `prompt_cache_key` and deterministic `session_id` headers across Chat-to-Responses, Responses-to-Responses, and Messages-to-Responses for compatible Responses upstreams (Command Code, OpenCode Go) across all catalog models, and derive deterministic content-anchored `X-OpenCode-Session` fallbacks before generating random UUIDs.
- Enable pricing-gated automatic Anthropic prompt caching (`cache_control`) on Responses-to-Anthropic forwarding paths, matching Chat-to-Anthropic behavior.
- Add configurable downstream `Retry-After` clamping (`gateway.retry_after_max_seconds`, default 300s) across all error paths including OpenAI passthrough and realtime handshakes.

### Fixed

- Close cache-write pricing admission gaps across direct and composite lanes, prevent double-counted budget holds by separating cached/non-cached input estimates, strip unpriced `cache_control` directives on OpenRouter and CN native Anthropic paths, and propagate 5m/1h TTL cache-creation usage.
- Fix Command Code 403 `MODEL_NOT_IN_PLAN` model-scoped cooldowns and failover, lane pricing/budget failover classification, composite all-targets exhaustion diagnostics, strict stream usage enforcement (including Hunyuan `total_tokens`), pre-generation rejection attempt accounting, and late WorkBuddy quota failover.
- Always emit `signature` fields on Anthropic thinking blocks, guard HTTP upload stalls (90s), restrict same-account connection-reset replays to HTTP/2 `REFUSED_STREAM` or pre-write resets on reused pooled connections, and strip Codex-internal headers from non-OpenAI upstreams.
- Guard Antigravity bare 429 responses against pool-wide cooldown cascades, honor longer `Retry-After` headers on structured model rate limits, and classify Antigravity compatibility streams with no content cleanly (failing over before output, or emitting a terminal error and releasing sticky affinity after output).
- Replace structurally truncated inline base64 images in place across Anthropic, Chat Completions, Responses, and Gemini request bodies without perturbing valid payloads or prompt cache prefixes.

## 0.3.23 - 2026-12-21

### Added

- Sync concrete channel-platform groups alongside composite routing groups so API keys can bind directly to individual providers (such as Command Code, Anthropic Direct, OpenAI Direct, and DeepSeek Direct). Load all paginated key groups and classify domestic and relay providers in the key creation dialog.
- Add server-side WorkBuddy daily auto check-in and manual check-in API/UI support.
- Enable automatic Anthropic prompt caching for Chat Completions requests targeting Claude models.

### Fixed

- Persist V2 sticky session affinity on normal account selection, keep warm composite channels preferred across turns, clear failed attempt bindings on failover, and recognize session headers across mainstream agent harnesses.
- Enable cross-platform 400 compatibility failover, normalize WorkBuddy reasoning and tool schemas, guard nil gin contexts in response commit checks, and clear dropped cache-creation hints across translated transports.
- Preserve the original request budget while evaluating translated Chat attempts without cache directives that did not reach the upstream, and fall back to the lane quote when a composite ceiling reservation exceeds available balance.
- Classify WorkBuddy refresh revocation (code 12153) as non-retryable, escalate repeated OAuth 401 failures to re-authentication required, and cool down restricted accounts (403 code 11140) without tripping the generic 403 counter.
- Map client-canceled `/v1/usage` and API key authentication cancellations to HTTP 499 instead of 503.

## 0.3.22 - 2026-12-21

### Fixed

- Preserve saved routing order, target enablement, weights, affinity and provider constraints during catalog refresh. Add new targets without promoting a deliberately demoted primary. Apply the same reconciliation to vendor and aggregate groups.

## 0.3.21 - 2026-12-21

### Fixed

- Accept boolean deferred-loading hints when translating complete Claude tool definitions to Chat Completions. Continue rejecting unsupported options.
- Reuse group and account lookups inside one model-list projection and retain the normal revision checks. Add OpenRouter platform presets from the provider and media registries.
- Clarify the legacy Cursor connection alongside Grok Build in the administrator interface and update the WorkBuddy China client version.

## 0.3.20 - 2026-12-21

### Fixed

- Dispatch composite Messages and Responses attempts using the selected provider adapter and its billing path. Allow native Gemini requests to advance to eligible Google-compatible targets.
- Advertise eligible media kinds and output modalities to model-list clients. Keep hosted media candidates separate from chat discovery and respect account selection and media eligibility.
- Split generation, understanding, synthesis, transcription and reranking filters in the model browser.

## 0.3.19 - 2026-12-20

### Added

- Show all listed models by default, connection badges, first-party publishers and separate generation, understanding, speech synthesis and recognition filters.
- Allow selected free accounts to follow verified free models as their catalogs refresh. Reconcile selections and vendor routes together, retaining fixed selections on other accounts.

### Fixed

- Include additional first-party publishers from public model listings without granting access to unselected models. Keep reasoning levels accessible while grouping them in the public browser.

## 0.3.18 - 2026-12-20

### Fixed

- Select the correct chat adapter and billing path after a cross-platform fallback. Index exact routes for catalog reads and expose eligible secondary targets even without aliases.
- Normalize aggregate allowlists once and match verified free embedding IDs while keeping unsupported media routes disabled.

## 0.3.17 - 2026-12-20

### Fixed

- Keep Kimi Coding, Kimi Coding Highspeed, and Grok Build Fast as distinct selectable routes when refreshing vendor groups.

## 0.3.16 - 2026-12-20

### Added

- Opt-in synchronization of first-party vendor composite groups and `omni-all` from models.dev (chat, lab rosters, and v2 image, video, speech, transcription, and embedding catalogs) with canonical model deduplication, hidden relay aliases, and full multi-channel fallback routing. The admin sync endpoint defaults to preview mode before applying changes.
- Account catalog previews group discovered models by capability and keep models visible even when their capability metadata is incomplete. Supplemental non-chat catalog entries do not establish account support or billing rates.
- Customer-facing Model Plaza and public portal overhaul: displays and filters first-party vendors, hides internal data-source and relay channel terminology, consolidates duplicate routes into one listing, and moves necessary clarifications into contextual help tooltips.

## 0.3.15 - 2026-12-19

### Fixed

- Composite route aliases recognize DeepSeek's official API short name `deepseek-flash` as the same model family as `deepseek-v4.1-flash` (DeepSeek documents `deepseek-flash` as DeepSeek-V4.1-Flash-1214), so the canonical `deepseek-v4.1-flash` route can hide and serve both spellings. Other versioned names remain distinct.


## 0.3.14 - 2026-12-19

### Added

- Exact composite routes can declare alternative public model spellings (`aliases`, up to 32). Lookups are case-insensitive and limited to the same model family, version and tier: `deepseek/deepseek-v4.1-flash` matches `deepseek-v4.1-flash`, while `-fast`, `-lite`, dated snapshots, free variants and other suffixes remain separate. Admin route dialogs can edit aliases for exact routes.
- Public composite model lists keep only the canonical route name; aliases resolve on requests and single-model lookups but are hidden from the list. A route is listed when any ordered fallback target has a schedulable account on its platform.
- Public model lists and details report the first-party vendor in `owned_by` (OpenAI) and `vendor` (OpenAI, Anthropic, catalog and Gemini shapes): DeepSeek, Moonshot for Kimi, Zhipu for GLM, Alibaba for Qwen, Tencent for Hunyuan, and so on. Relay platform names never appear; unknown names fall back to `omnihive`.

### Fixed

- A composite-group request whose model cannot be resolved no longer reaches the dispatcher and fails with 400 `action_not_implemented`; chat, responses and messages endpoints return 404 `model_not_found`.
- Failover across a route's targets uses the serving target's upstream model for pricing, including deferred usage workers, so an aliased request served by a fallback platform is priced by that platform's model.


## 0.3.13 - 2026-12-19

### Changed

- WorkBuddy requests identify as the current desktop clients: China build 5.13.1 (CLI 2.185.0) and WorkBuddy AI 5.12.5 (CLI 2.181.0), with OpenAI SDK 7.39.0 Stainless headers, `X-Agent-Type: main` and `X-Private-Data: true`. Requests for `custom:` and `custom-local:` models omit `X-Private-Data` and `X-Agent-Intent`, matching the official CLI.
- The built-in Claude Code CLI identity moves from 2.1.258 to 2.1.321, the minimum version upstream accepts for `claude-fable-5-2`. `OMNIHIVE_CLAUDE_CLI_VERSION` still overrides it.
- The Grok CLI identity moves from 1.0.44 to 1.0.46.
- Requests to official OpenCode upstreams use `opencode/1.19.6` as the User-Agent instead of `opencode/1.0.0`, which Cloudflare increasingly rejects as a non-client signature.

### Fixed

- An upstream stream that ends before its first semantic output is again recorded as interrupted for settlement review instead of being replayed on another account. v0.3.11 retried these accepted requests, which could bill the same request twice. Non-semantic prelude events are still held back, so the client receives a clean error rather than a partial stream.
- A WorkBuddy stream that ends before its first event keeps the underlying cause in the error and is no longer replayed on another account.
- The model-capability release generation advances to bind the v0.3.12 change to native catalog evidence hashing, restoring the release dependency check.
- The quality gate falls back to Launchpad when the Ubuntu pool no longer serves a pinned PostgreSQL, Redis or jq package.

## 0.3.12 - 2026-12-19

### Fixed

- Parallelize rollback candidate eligibility checks and checksum/manifest downloads, cache verified release manifest floors in memory, increase the remote release lookup timeout to 25s, and fall back to cached API responses or the GitHub `releases.atom` feed when the GitHub API returns 403/429 rate limits.
- Compute the native upstream model catalog evidence hash from canonical parsed models and metadata instead of raw HTTP response bytes, preventing false 409 review conflicts when applying WorkBuddy model catalogs.

## 0.3.11 - 2026-12-19

### Added

- Configurable generation wall-clock deadline (`gateway.generation_deadline_seconds`, default `1800` seconds, valid range `60-7200`) applied to both HTTP and WebSocket generation turns.
- Configurable periodic model catalog refresh interval (`model_catalog_refresh_interval_minutes` / `MODEL_CATALOG_REFRESH_INTERVAL_MINUTES`, default `360` minutes, valid range `5-1440`), with immediate first-tick discovery for newly added active accounts when periodic refresh is enabled.

### Fixed

- `/v1/responses` Chat Completions fallback buffers non-semantic prelude events (`response.created`, `response.in_progress`) until the first semantic output chunk, allowing seamless account failover on early upstream stream resets or unexpected EOFs without committing partial downstream headers.
- WorkBuddy SSE normalization converts pre-data stream termination into a failover error instead of aborting the request when the client has not disconnected.
- Admin manual OAuth credential refresh (`POST /api/v1/admin/accounts/:id/refresh`) now supports WorkBuddy OAuth accounts.

## 0.3.10 - 2026-11-26

### Added

- The account model selector can keep an aliased model available under its original name, and previews the request names the account will serve before saving.

### Fixed

- Restricted accounts continue to list and serve selected models that have no aliases. Adding an alias keeps its upstream target private unless the original name is explicitly published.
- Composite groups ignore out-of-scope identity mappings when deciding which platform owns a model.
- The admin model picker shows no models for accounts set to disable all models.
- Model probes, capability sync and availability checks include restricted models that have no alias.
- Restricted DeepSeek accounts keep the literal `[1m]` suffix of selected model names.

## 0.3.9 - 2026-11-26

### Fixed

- Saving an account's model scope works without aliases. Adding aliases to a restricted account includes their upstream targets in the saved scope.
- Account model selection uses one set of rules across individual and bulk edits. Disabling all models requires explicit intent and a reason. Bulk edits also require confirmation.
- Startup repairs recognized legacy automatic freezes and records the original scope for rollback. Administrator restrictions and inconsistent managed accounts are preserved.
- Routine Grok and Cursor OAuth token renewal no longer invalidates the account's model catalog. Accounts whose catalog is older than their current identity are rediscovered automatically on the next worker run, so groups no longer drop to zero models.

## 0.3.8 - 2026-11-25

### Fixed

- **Scheduled model discovery rejected**: v0.3.6 changed pinned discovery/registry dependencies but re-bound the model-capability release at the same generation, so every account's scheduled discovery was rejected as "same generation, different source" and kept stale model lists. The reviewed generation now advances (catalog records, prices, presets and aliases are unchanged), and CI fails if a release manifest changes without advancing its generation relative to the previous tag.

## 0.3.7 - 2026-11-25

### Fixed

- **Group price conflicts**: Catalog price comparison now uses only the effective billing terms (rates, multipliers, time-of-day and conditional prices, and long-context tiers that actually apply). Record IDs, channel bindings and interval ordering no longer make identically priced models appear as "priced by group". Genuine price differences are still reported.
- **Antigravity privacy after refresh**: The shared OAuth refresh path rereads the persisted account after saving refreshed credentials, so the follow-up privacy-mode write is checked against the current identity and is saved instead of being retried on every refresh. Re-authorizing to a different project or email is still rejected.

## 0.3.6 - 2026-11-25

### Fixed

- **Free lanes and Antigravity routing**: OpenCode Zen free, OpenRouter `:free` and Kilo free models resolve to an explicit zero-price free-lane tariff, and Antigravity tier variants (for example `-high`, `-low`, `-thinking`) use their base model's rate card, so these published models are routable again instead of appearing in the plaza without a usable route.
- **Discovery after token refresh**: Routine Antigravity token renewal keeps the account's catalog identity when the project is unchanged, and post-refresh privacy writes compare against the refreshed account, so discovered models no longer go stale every refresh. Changing the project still invalidates discovery.
- **Upgrade baseline freeze**: The v0.3.4 selection-freeze marker is no longer treated as an administrator deny-all restriction on native discovery.
- **Catalog billing state**: Model billing is aggregated only from routable offers, so unroutable historical records no longer turn a consistently priced model into "priced by group" (conflict). Genuine price differences between groups are still reported.
- **In-site update checks**: Release discovery uses ETag caching and falls back to the release redirect when GitHub's anonymous API limit is reached; downloads keep checksum and signature verification. `UPDATE_GITHUB_TOKEN` is still used when set.
- **Configuration diagnostics**: Decimal money and rate settings (balances, thresholds, rates, multipliers, caps) are recognised as numbers instead of being flagged invalid.

## 0.3.5 - 2026-11-24

### Security

- Updated `github.com/gorilla/websocket` to the upstream fix for GO-2026-6278 (weak PRNG for client mask keys).

### Fixed

- **OAuth re-authorization**: Re-authorizing an existing OAuth account whose credentials are stored encrypted no longer fails with "Credential version changed". The confirmation writes against the credential revision captured at review, so a genuine concurrent rotation still returns a conflict and stale drafts must be reviewed again.
- **Scheduler catalog updates**: Busy bucket rebuilds after model catalog or group changes are retried with backoff instead of logging an error every poll; events are acknowledged only after the rebuild is applied.
- **Admin settings**: Numeric settings (balance, concurrency, SMTP port, retention and others) save as numbers instead of failing with HTTP 400; sensitive security changes use TOTP step-up; the deployment-managed Passkey RP ID is read-only.
- **Admin catalog and connections**: Model catalog quick-filter counts come from the full snapshot; the connection wizard keeps only discovered models and no longer shows "verified" before a probe runs; channel plaza publication uses the group-scoped flow; "Clear all" clears model mappings too.
- **Console**: Archived projects show their archived state; duplicate scope banners, empty-date usage requests and empty project-key action submissions are removed; MCP settings show inline validation.
- **Public pages and layout**: No horizontal overflow on mobile pricing, plaza and model detail pages; key usage and legal pages use the public shell and shared theme; Cmd+K lists docs, compatibility and compare; disabled features are not reachable by direct URL.
- **Localization**: Remaining hard-coded Chinese strings in admin, profile and settings pages are translated in both languages.

## 0.3.4 - 2026-11-23

### Added

- **Personal and project key onboarding**: Self-service personal keys, project-scoped key issuance, fail-closed scope/access checks, and a first-run checklist for starting with a personal key or joining a workspace project.
- **Model catalog provenance and 3-axis status**: Public and project catalog views expose `source`, `availability`, and `billing` independently, with per-field provenance and common facts on model details.
- **Admin model catalog**: Platform admins can inspect catalog identity, provenance, account/route offers, pricing waterfalls, and diagnostic quick filters from the admin console.
- **Configuration diagnostics**: Admin-only effective configuration API reports each setting's value, authority, source, fallback chain, restart/reset semantics, and hard/soft gate state without exposing secrets.
- **Verified scheduled backups**: Backup jobs persist scheduler state and object manifests, verify uploaded remote objects before completion, and expose scheduler health plus the last verified backup.

### Changed

- Settings now resolve through declared authority layers: `deployment` uses env > YAML > default, `database_override` uses DB > env > YAML > default, `database_only` uses DB > default, and versioned artifacts remain artifact-only.
- Catalog refresh is opt-in with `MODEL_CATALOG_REFRESH_ENABLED=false`; the default log format is JSON.
- New-user balance and concurrency are database-authoritative defaults (`0` and `5`) and are only seeded during installation.
- Backup S3 credentials use a dedicated AES-256-GCM envelope key when `BACKUP_SECRET_ENCRYPTION_KEY` is configured, while legacy TOTP-encrypted credentials remain readable during the rollback window.
- Update and rollback eligibility is resolved from the highest of the oldest supported release, the persisted database floor, and the verified artifact floor before download or replacement.

### Fixed

- General account edits preserve model mapping and allowlist selections when `preserve_model_selection` is used, instead of silently overwriting them.
- Project key listing and issuance expose the credential only on first issuance; replays return refreshed metadata without repeating the secret.

### Security

- Effective configuration responses, logs, audits, and cache snapshots never return secret values; sensitive settings report only `configured`, source, and key metadata.
- Turnstile, WebAuthn/passkey, and Ops expose derived hard/soft gate state and fail closed when a required gate is unavailable or incomplete.
- Backup secret envelope decryption failures are never reinterpreted as plaintext.

### Upgrade notes

- Migrations `339` through `343` are additive. Back up PostgreSQL, application data, and persistent keys before upgrading.
- Configure `BACKUP_SECRET_ENCRYPTION_KEY` (64 hex characters) before storing or rotating backup S3 credentials. Existing legacy TOTP-encrypted backup credentials remain readable and are marked `migration_required` until re-encrypted.
- The v0.3.4 artifact rollback floor is `0.3.0`; the oldest supported release remains `v0.2.5`, and the database floor is not raised. v0.3.3 can still read its legacy backup fields.
- Installations that previously relied on the old code default for `model_catalog_refresh_enabled=true` now default to `false`; set the variable explicitly to opt in.

## 0.3.2 - 2026-11-22

### Added

- **Full configured platform catalog & multimodal plaza**: Configured platforms now project their complete catalog inventory (including text, image, video, audio, and embedding modalities and actions) to the Model Plaza with explicit `availability_state` (`live` vs `catalog_only`) while keeping live routing and pricing gates unchanged.
- **First-class WorkBuddy platform (CN & Global)**: Native OAuth device login, usage snapshots, model discovery, and multi-protocol gateway support (`chat_completions`, `messages`, `responses`, `generate_content`), backed by migration `335_workbuddy_platform.sql`.
- **Keyless free model lanes (OpenCode Zen Free & Kilo)**: Added `zen_free` account mode on `opencode_go` and first-class `kilo` platform (`free` keyless lane and `apikey` lane, migration `336_kilo_platform.sql`), complete with strict free-lane admission filters, sanitized upstream errors, and full frontend onboarding/monitor/key-usage UI.

### Fixed

- **Complete upstream model discovery & multimodal metadata**: Fixed Kimi Coding model discovery failure (`upstream_model_sync_discovery_unconfirmed`) and enriched multimodal modality/action/context metadata across configured providers.
- **Default workspace membership onboarding & backfill**: Automatically provisions idempotent Default workspace memberships on user creation (registration, OAuth, admin creation) with strict `projects.read` + `models.read` RBAC isolation, and backfills existing active accounts via migration `334_backfill_default_workspace_members.sql`. Migration `337_default_workspace_role_source.sql` adds `workspace_members.inherits_global_role`, repairs the role source for restored defaults whose id is not workspace `1`, and keeps automatic memberships inheriting the global role while manual role assignments stay independent. Companion migration `338` completes the backfill of automatic administrator role sources and adds the member-lookup composite index used by workspace membership queries.
- **URL allowlist toggle & connection probe diagnostics**: Fixed `URLAllowlist.Enabled=false` still passing default upstream host lists while preserving HTTPS and private-IP SSRF protections; stopped `ProbeConnection` from swallowing build/network errors as `EVIDENCE_UNAVAILABLE`/`CHECK_UNSUPPORTED` and surfaced actionable, redacted failure details in the UI.

### Security

- **Fail-closed outbound checks**: Disabling the URL allowlist no longer widens upstream reachability; HTTPS enforcement, private-host blocking and redirect refusal remain in force for connection probes, WorkBuddy login/poll and account tests.
- **WorkBuddy credential handling**: Native OAuth access and refresh tokens stay inside the encrypted credential store and are never echoed; only the non-sensitive `site`, `uid`, `domain`, `enterprise_id`, `expires_at` and `refresh_expires_at` metadata is projected back to callers, and upstream diagnostics are redacted.
- **Kilo free/paid lane isolation**: The keyless `free` lane omits `Authorization`, admits only `isFree: true` discovery, and sanitizes upstream errors; switching to `apikey` requires clearing the public credential so a free identity cannot silently become a paid one.
- **Metering and credential audit hardening**: Cache-hit receipts bind to the frozen pricing source, credential secret guard replays are rejected, and the encrypted credential backfill is replayed idempotently. Plaza `availability_state`, catalog-only entries and price projections never grant routing access; live authorization and pricing gates remain authoritative.

## 0.3.1 - 2026-11-22

### Added

- For stateless Responses requests to GPT-6.2 and later models on OpenAI API key accounts, the gateway moves top-level `instructions` into the first `developer` input message so they stay inside the cached prompt prefix (OpenAI bills top-level instructions on these models at the uncached rate). Disable with `GATEWAY_OPENAI_INSTRUCTIONS_CACHE_HOIST=false`.

### Fixed

- Update checks rank a prerelease below the release with the same version, so release candidates are offered the final release.

## 0.3.0 - 2026-11-22

### Added

- Project billing views connect quotes, request attempts, receipts and ledger movements for reconciliation.
- The console exposes model verification and routing decisions. Playground requests use project keys and verified connections.
- Restore drills use an independent journal and exercise recovery against PostgreSQL with live foreign keys.

### Changed

- Pricing lookups index normalized model names. Restore status checks reuse cached observations and distinguish journal outages.
- CI gates cover backend and frontend checks, contract validation, generated-file drift, dependency independence and deployment smoke checks.

### Fixed

- Streaming Chat usage counters retain observed values across frames. Missing usage or pricing evidence routes affected requests to review.
- Restore fencing accounts for each admitted request. Playground scheduling retains the connection selected at admission.

### Security

- Provider credentials use encrypted storage. Account scheduling isolates records with unreadable credentials.
- Outbound URL checks restrict server-side request forgery (SSRF). TOTP verification rejects replayed codes.
- Rollback rejects unauthenticated release manifests.
