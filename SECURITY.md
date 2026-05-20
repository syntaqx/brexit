# Security

Brexit is a prototype. It does not handle real customer money, does not
hold a sponsor bank relationship, money transmitter license, BSA/AML
program, SOC 2, PCI DSS, or any compliance certification. It is not a
fintech product, and nothing in this repository should be operated as
one.

The playground at [app.brexit.dev](https://app.brexit.dev) is hosted
against vendor *sandboxes* (Lithic, Plaid, Persona, Mindee, QuickBooks
Online). No production vendor credentials are stored anywhere in the
deployment. The seed data is fictional.

## Reporting a vulnerability

If you find a security issue in the prototype - anything that would
expose seeded customer data across tenants, leak operator-only
surfaces, or break the auth or audit story - please report it
privately.

- **Preferred:** GitHub Security Advisories on this repo
  ([github.com/syntaqx/brexit/security/advisories/new](https://github.com/syntaqx/brexit/security/advisories/new)).
- Or email **security@brexit.dev** (the inbox is monitored).

Please don't open public issues for security reports. I'll respond
within a few business days and aim to ship a fix or document the
boundary within a reasonable window for a prototype.

## What's in scope

- Cross-tenant data exposure on `app.brexit.dev` or `sudo.brexit.dev`.
- Authentication or authorization bypass on the API at `api.brexit.dev`.
- Token-leak, audit-bypass, or impersonation-escalation paths.
- Webhook signature-verification bypass on `webhooks.brexit.dev`.

## What's not in scope

- Anything that requires social engineering an operator.
- Rate-limit absence on demo-only endpoints (this is a prototype
  playground; the live site is fronted by Cloudflare with sane
  defaults but not tuned per-route).
- Findings that depend on the project being treated as a regulated
  financial product. It isn't.
- Stylistic / dependency-version reports without a demonstrable
  exploit.

Thanks for reading.
