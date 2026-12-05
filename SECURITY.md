# Security Policy

## Reporting a vulnerability

Do not open a public issue or pull request for a security problem.

Please report vulnerabilities privately through GitHub's **Report a vulnerability** button on this repository's **Security** tab (`/security/advisories/new`).

Include:

- What can be reached or broken, and under what configuration (single-server Compose or local development).
- Steps, a request or a minimal sample file that reproduces it.

We will acknowledge receipt, confirm the impact and coordinate a fix before public disclosure.

## Scope

Reports are welcome for everything in this repository:

- The server, its panel, public feed endpoints and license/certificate handling (`cmd/`, `internal/`, `ee/`, `web/`).
- The install, backup and restore scripts (`deploy/`, `scripts/`).
