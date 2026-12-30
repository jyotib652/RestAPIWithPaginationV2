# Interview Talking-Points Summary: Okta OIDC Dual-Mode SSO, JIT User Sync & Pragmatic Go Architecture

Keep this summary handy for backend and Go engineering interviews to explain the architectural decisions behind `RestApiWithPaginationV2`.

---

## 1. Why Okta Access Tokens Over ID Tokens for APIs
* **Talking Point:** *"We validate Okta Access Tokens (`aud = api://default` or a custom resource URI) rather than ID Tokens. In OAuth 2.0/OIDC, ID Tokens are meant for the frontend client to read user identity, whereas Access Tokens target the backend resource server—preventing confused-deputy token replay across apps and letting us embed custom `groups` claims directly on the token."*
* **Key Takeaway:** Demonstrates understanding of OAuth 2.0 vs. OIDC token boundaries, audience (`aud`) validation, and confused-deputy attack prevention.

## 2. Zero-Friction Integration via Consumer-Side Interfaces (`TokenVerifier` & `UserSyncer`)
* **Talking Point:** *"Instead of coupling HTTP middleware to a specific auth library, `auth.Authenticate` depends on a single-method `TokenVerifier` interface (`ParseAccessToken`). When adding Okta OIDC, our existing middleware, `RequireRole` RBAC checks, and `UserHandler` required zero changes."*
* **Key Takeaway:** Highlights idiomatic Go design—defining minimal consumer-side interfaces (`TokenVerifier`, `UserSyncer`) rather than bloated producer-side interfaces.

## 3. Resilient Dual-Mode Auth (`CompositeVerifier`)
* **Talking Point:** *"We built a `CompositeVerifier` that validates Okta RS256 tokens via cached JWKS public keys when `OKTA_ISSUER` is configured, while falling back to local HS256 JWT verification. That keeps local login accounts working seamlessly during local development or an IdP outage."*
* **Key Takeaway:** Shows practical production resilience, zero-downtime migration support, and graceful degradation when an external identity provider is unavailable.

## 4. Just-In-Time (JIT) User Provisioning & Security Guards
* **Talking Point:** *"On a valid Okta login, `UpsertSSOUser` normalizes the email, maps Okta groups to `admin`/`viewer`/`user`, and upserts the user into PostgreSQL (`ON CONFLICT (email) DO UPDATE`) so SSO users appear in our cursor-paginated `GET /api/v1/users` endpoint and `AuthClaims.Subject` maps to our local UUID. New SSO rows use a non-bcrypt password sentinel (`!okta-sso-managed!`) so local password logins are always rejected, and deactivated users (`user_active = FALSE`) are blocked immediately without falling through to local JWTs."*
* **Key Takeaway:** Connects identity federation to local relational data consistency, idempotent SQL upserts, and defense-in-depth account security.

## 5. High-Confidence Offline Testing (84.7% Statement Coverage)
* **Talking Point:** *"Instead of mocking OIDC internals or skipping auth tests without an Okta tenant, we spun up a local `httptest.Server` serving an OIDC discovery document and RSA-2048 JWKS keys in `okta_test.go` to test real RS256 signature verification, audience checks, group-to-role precedence, and JIT sync end-to-end."*
* **Key Takeaway:** Demonstrates disciplined engineering—testing real cryptographic verification and real PostgreSQL constraints without external SaaS dependencies.

---

## 6. Pragmatic Architecture: Refraining from Microservices & Temporal Overkill

### Debunking the Myth: *"You Need Temporal for Crash Recovery"*
* **Talking Point:** *"A common misconception is that you must deploy a heavy Temporal cluster so background jobs survive container crashes or restarts. In reality, any transactional PostgreSQL-backed job queue (such as River or `SELECT ... FOR UPDATE SKIP LOCKED`) gives you full crash durability with zero extra infrastructure—because job state is persisted on disk inside PostgreSQL."*
* **How Crash Recovery Works Without Temporal (`SKIP LOCKED` / River):**
  1. When a Go worker claims a job (e.g., sending a welcome email or webhook), it acquires a row-level lock or sets a `locked_until` heartbeat timestamp in PostgreSQL.
  2. If the Go container crashes, OOMs, or restarts mid-execution, PostgreSQL automatically releases the lock (or the heartbeat expires).
  3. Upon restart—or on another healthy replica—a worker immediately reclaims the unfinished job and retries it with exponential backoff. **Zero jobs are lost and zero downtime occurs.**
* **Transactional Outbox for Free:**
  * With Temporal, you have to coordinate a PostgreSQL write (`INSERT INTO users ...`) with a separate network call (`temporalClient.ExecuteWorkflow(...)`), creating dual-write failure modes.
  * With a PostgreSQL queue, you insert the `users` row and the `jobs` row **inside the exact same `BEGIN ... COMMIT` transaction**—either both succeed atomically or both roll back.

### When Temporal Is Justified vs. Overkill

| Workload Type | Recommended Choice | Architectural Rationale |
| :--- | :--- | :--- |
| **Emails, webhooks, push notifications, audit logs, token cleanup** | **PostgreSQL Queue (`River` / `SKIP LOCKED`)** | Short-lived tasks (`< 30s`) with automatic retries and crash recovery—zero extra clusters, ports, or RAM overhead. |
| **2–3 step sequential workflows** (e.g., create user -> welcome email -> audit log) | **PostgreSQL Queue (`River` / `SKIP LOCKED`)** | Each step enqueues the next job transactionally inside PostgreSQL. |
| **Multi-week human-in-the-loop sagas** (e.g., waiting 14 days for external bank settlement + compensating rollbacks across 5 external APIs) | **Temporal** | Temporal's deterministic event-sourced replay shines when a single workflow sleeps for days/months and orchestrates complex multi-service rollbacks. |

* **Key Takeaway:** Shows senior-level architectural restraint—avoiding Java/C#-style distributed monoliths, unnecessary gRPC hops, and heavy Temporal clusters in favor of a lean, fast, single-binary Go + PostgreSQL system.
