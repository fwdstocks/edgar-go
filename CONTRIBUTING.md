# Contributing to `edgar-go`

Thank you for contributing to `edgar-go`!

## Development Setup

```bash
git clone https://github.com/fwdstocks/edgar-go.git
cd edgar-go
go vet ./...
go test -race -v ./...
```

## Guidelines

1. **Zero network calls in unit tests** — Use the exported offline parsers (`ParseCompanyFacts`, `ParseFrame`, `ParseFormIndex`, `ParseRecentFilings`, `ParseSubmission`, `ParseInstance`) with `httptest.NewServer` or fixture files.
2. **Respect SEC Fair-Access rules** — Never bypass the shared 10 req/s token bucket or omit the `User-Agent` header.
3. **Preserve document order** — Do not unmarshal order-sensitive SEC JSON structures (`companyfacts`, `company_tickers.json`) into unordered Go `map`s.
4. **Minimal dependencies** — Prefer the Go standard library before proposing new external modules.

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
