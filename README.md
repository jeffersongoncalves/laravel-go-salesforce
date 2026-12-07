![Laravel Go Salesforce](banners/laravel-go-salesforce.png)

# Laravel Go Salesforce

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-salesforce?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-salesforce/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-salesforce/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-salesforce/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-salesforce?style=flat-square)](LICENSE.md)

[Salesforce REST API](https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/) client for [Laravel for Go](https://go.laravel.com): SOQL queries, SOSL search and sObject CRUD. It signs in with the OAuth username-password flow, caches the session (token + instance URL) for two hours, and signs in again once when the API answers 401.

Go port of [jeffersongoncalves/laravel-salesforce](https://github.com/jeffersongoncalves/laravel-salesforce).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-salesforce
```

```go
import salesforce "github.com/jeffersongoncalves/laravel-go-salesforce"

laravel.Options{
	Packages: []laravel.Package{salesforce.New()},
}
```

| Env | Default | |
|---|---|---|
| `SALESFORCE_CLIENT_ID` | | Connected app consumer key |
| `SALESFORCE_CLIENT_SECRET` | | Connected app consumer secret |
| `SALESFORCE_USERNAME` | | |
| `SALESFORCE_PASSWORD` | | |
| `SALESFORCE_SECURITY_TOKEN` | | Appended to the password |
| `SALESFORCE_LOGIN_URL` | `https://login.salesforce.com` | `https://test.salesforce.com` for sandboxes |
| `SALESFORCE_API_VERSION` | `v59.0` | |

The session is kept in the application's cache (`CACHE_STORE`) under `salesforce.access_token`.

## Usage

```go
sf := salesforce.From(ctx)

result, err := sf.Query(ctx, "SELECT Id, Name FROM Account LIMIT 10") // totalSize, done, records
sf.Search(ctx, "FIND {Acme} IN NAME FIELDS RETURNING Account(Id, Name)")

accounts := sf.SObject("Account")
accounts.Find(ctx, "001xx", "Id", "Name")
created, err := accounts.Create(ctx, map[string]any{"Name": "Acme"}) // id, success, errors
accounts.Update(ctx, "001xx", map[string]any{"Name": "Acme Inc"})
accounts.Delete(ctx, "001xx")
accounts.Describe(ctx)

sf.Request(ctx, "GET", "/limits", nil, nil) // anything else under /services/data/<version>
```

Errors come back as `error`: `*APIError` with Salesforce's first error message (or the sign-in's `error_description`), status and body, the HTTP error, or the cache error. `salesforce.WithConfig(cfg)` builds a client without the env.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
