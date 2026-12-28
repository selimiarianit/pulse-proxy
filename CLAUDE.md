# CLAUDE.md

Reverse proxy në Go me rate limiting per-IP. Vetëm standard library.

## Struktura

- `cmd/proxy`: pika e hyrjes (konfigurimi, HTTP server, graceful shutdown)
- `internal/proxy`: konfigurimi, reverse proxy dhe middleware-i i rate limiter-it

## Komandat

```sh
go build ./...                    # kontrollon që gjithçka kompajlohet
go build -o bin/ ./cmd/proxy      # prodhon binarin në bin/
go test ./...
go test -race ./...               # kërkon cgo dhe gcc në PATH
go vet ./...
gofmt -w .
```

Para se një ndryshim të quhet i përfunduar: `gofmt -w .`, `go vet ./...` dhe `go test ./...` (me `-race` nëse ka gcc).

## Konfigurimi

| Variabla | E detyrueshme | Default | Përshkrimi |
| --- | --- | --- | --- |
| `UPSTREAM_URL` | po | - | URL absolute `http`/`https` ku përcillen kërkesat |
| `LISTEN_ADDR` | jo | `:8080` | Adresa ku dëgjon proxy |

## Rregullat e kodit

- Çdo error trajtohet eksplicit. Nëse injorohet qëllimisht, shkruaj `_ =` me një koment që shpjegon pse.
- `context.Context` është parametri i parë i çdo funksioni që bën I/O.
- Interface-t janë të vogla dhe përcaktohen në paketën që i konsumon, jo në atë që i implementon.
- Testet janë table-driven, me `t.Run` për çdo rast.
