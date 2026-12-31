module github.com/occupysaas/serenehr

go 1.27

// Fixes known vulnerabilities of earlier releases.
toolchain go1.27.5

require (
	filippo.io/age v1.4.0
	github.com/coreos/go-oidc/v3 v3.22.0
	github.com/jackc/pgx/v5 v5.14.0
	github.com/oapi-codegen/runtime v1.10.1
	golang.org/x/crypto v0.62.0
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	golang.org/x/oauth2 v0.38.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.45.0
)

require (
	filippo.io/hpke v0.4.0 // indirect
	github.com/apapsch/go-jsonmerge/v2 v2.0.0 // indirect
	github.com/go-jose/go-jose/v4 v4.1.8 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)
