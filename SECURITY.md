# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in `edgar-go`, please do **not** open a public GitHub issue. Email `dev@fwdstocks.com` with details and reproduction steps. We will respond within 48 hours.

## SEC Identity & Privacy

`edgar-go` sends the `identity` string passed to `edgar.New(identity)` as the HTTP `User-Agent` header on every request to `www.sec.gov` and `data.sec.gov`, as required by SEC EDGAR Fair-Access policy. Never pass secrets or API tokens in the `identity` string.
