# Documentation

Human and agent entry points for this boilerplate. Prefer these files over leftover product notes — there are none left on purpose.

| Doc | Audience |
|-----|----------|
| [ARCHITECTURE.md](./ARCHITECTURE.md) | Anyone new to the repo |
| [DEVELOPMENT.md](./DEVELOPMENT.md) | Local setup and production |
| [EXTENDING.md](./EXTENDING.md) | Adding a feature on top of the starter |
| [onboarding-kurulum.md](./onboarding-kurulum.md) | AI-assisted sign-up, template gallery, SetupPlan, undo (CF-140) |
| [odeme.md](./odeme.md) | Payments runbook: iyzico/PayTR env, webhook URLs, sandbox vs live (CF-154) |
| [channels/mesaj-bicimi.md](./channels/mesaj-bicimi.md) | Message format per channel: source Markdown subset, what each channel receives, API channel note (CF-177) |
| [konusma-sahipligi.md](./konusma-sahipligi.md) | Who answers a conversation (nobody, a person, the AI): transitions, shadow log, backfill (MCF-14) |
| [bildirimler.md](./bildirimler.md) | Notification inventory: every event, channels, text, preferences and quiet hours (CF-157) |
| [entegrasyon-kilavuzu.md](./entegrasyon-kilavuzu.md) | Where the customer-facing integration guide lives, how its samples are verified, how the SDKs are versioned and published (CF-199) |
| [webview-bridge.md](./webview-bridge.md) | Mobile webview bridge contract between a native app and the widget (CF-199) |
| [../AGENTS.md](../AGENTS.md) | Agent skill index |
| [../CONTRIBUTING.md](../CONTRIBUTING.md) | Day-to-day contribution rules |
| [../backend/README.md](../backend/README.md) | Go API |
| [../backend/docs/README.md](../backend/docs/README.md) | Auth, errors, OpenAPI |
| [../frontend/README.md](../frontend/README.md) | Next.js BFF |

Canonical config is the **repo-root** `.env` (not `backend/.env` or `frontend/.env.local`).

Agent playbooks: [`.agents/skills/`](../.agents/skills).
