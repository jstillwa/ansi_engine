# Security Policy

## Supported Versions

Security fixes are applied to the latest release series on `main`:

| Version | Supported |
| :--- | :---: |
| `0.1.x` | Yes |
| `< 0.1.0` | No |

## Reporting a Vulnerability

Do not open a public GitHub issue for suspected security vulnerabilities.

Report vulnerabilities privately using [GitHub Security Advisories](https://github.com/jstillwa/ansi_engine/security/advisories/new). Include:

- Affected version or commit SHA
- Minimal reproduction input (`.ans`, `.diz`, menu JSON, or CLI invocation)
- Expected versus actual behavior and security impact

You should receive an initial acknowledgment within 7 days. Once a fix is verified, a patched release and advisory will be published.

## Credential and Webhook Hygiene

`ansi_engine` interacts with Slack and Mattermost APIs via environment variables (`SLACK_BOT_TOKEN`, `SLACK_WEBHOOK_URL`, `MATTERMOST_TOKEN`, `MATTERMOST_WEBHOOK_URL`):

- Store tokens and incoming webhook URLs in environment variables or a secret manager; never hardcode them in scripts, shell history, tests, or git commits.
- Use `--dry-run` when debugging or sharing generated payloads so credentials are not sent or exposed.
- Scope Slack bot tokens strictly to the minimum required OAuth permissions (`files:write`, `chat:write`, and optionally `channels:join` or `chat:write.customize`).
- `ansi-engine serve-menu` is a local development and demo server that does not perform Slack request signature verification or TLS termination. If you expose its endpoints beyond `localhost`, place it behind a TLS reverse proxy and add platform authentication/signature checks.
