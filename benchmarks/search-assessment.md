# Reviewed search fixtures

These judgments apply to the synthetic provider results in
`internal/search/qualification_quality_test.go`. They are deterministic
examples and do not establish live provider quality.

| Query | Judgment | Ranking and duplication | Provider reliability | Freshness |
|---|---|---|---|---|
| Go context cancellation | Context API and cancellation example are relevant. The unrelated result is irrelevant. | Context is first after fusion. Its tracking-parameter variant is merged. | The two fixture providers return results. | No publication dates supplied, so freshness is unknown. |
| SQLite transaction isolation | Transactions is relevant. The other page is unrelated. | The shared transactions result ranks first and is merged. | Both fixture providers return results. | No publication dates supplied, so freshness is unknown. |
| Go context cancellation, rate-limited provider | The successful provider returns the relevant context page. | One result remains visible in the partial response. | The second provider is explicitly rate-limited and the failure is recorded in local statistics. | Retrieval time is present. Source publication freshness remains unknown. |

Use the opt-in live-provider suite for actual provider observations. Assess
source dates independently of retrieval timestamps before making freshness
claims. No live-provider reliability or comparative quality claim is made.
