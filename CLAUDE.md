# CLAUDE.md

Reverse proxy në Go me rate limiting per-IP, circuit breaker dhe metrika. Vetëm standard library.

## Struktura

- `cmd/proxy`: pika e hyrjes (konfigurimi, HTTP server, graceful shutdown)
- `internal/proxy`: konfigurimi, reverse proxy, rate limiter, circuit breaker, metrikat, autentikimi i `/metrics` dhe router-i

## Endpoint-et lokale

`GET /healthz` (proxy është gjallë, pavarësisht upstream-it) dhe `GET /metrics` (formati Prometheus) shërbehen nga vetë proxy: nuk përcillen, nuk kufizohen nga rate limiter-i dhe nuk numërohen në metrika. Çdo gjë tjetër shkon te upstream-i.

## Komandat

```sh
go build ./...                    # kontrollon që gjithçka kompajlohet
go build -o bin/ ./cmd/proxy      # prodhon binarin në bin/
go test ./...
go test -race ./...               # kërkon cgo dhe gcc në PATH
go vet ./...
gofmt -w .
docker build -t pulse-proxy .     # GO_VERSION në Dockerfile duhet të përputhet me go.mod
```

Para se një ndryshim të quhet i përfunduar: `gofmt -w .`, `go vet ./...` dhe `go test ./...` (me `-race` nëse ka gcc).

## Konfigurimi

| Variabla | E detyrueshme | Default | Përshkrimi |
| --- | --- | --- | --- |
| `UPSTREAM_URL` | po | - | URL absolute `http`/`https` ku përcillen kërkesat |
| `LISTEN_ADDR` | jo | `:8080` | Adresa ku dëgjon proxy |
| `RATE_LIMIT_RPS` | jo | `10` | Kërkesa në sekondë për IP (numër dhjetor pozitiv) |
| `RATE_LIMIT_BURST` | jo | `20` | Kapaciteti i token bucket-it për IP |
| `TRUST_PROXY_HEADERS` | jo | `false` | IP-ja e klientit nga `X-Forwarded-For`; e sigurt vetëm pas një load balancer-i që e mbishkruan header-in |
| `METRICS_TOKEN` | jo | bosh | Bearer token për `/metrics`; bosh do të thotë pa autentikim |
| `BREAKER_FAILURE_THRESHOLD` | jo | `5` | Gabime radhazi (error transporti ose 5xx) që hapin qarkun |
| `BREAKER_RECOVERY_TIMEOUT` | jo | `30s` | Sa qëndron i hapur qarku para një kërkese provë (`time.ParseDuration`) |

## Rregullat e kodit

- Çdo error trajtohet eksplicit. Nëse injorohet qëllimisht, shkruaj `_ =` me një koment që shpjegon pse.
- `context.Context` është parametri i parë i çdo funksioni që bën I/O.
- Interface-t janë të vogla dhe përcaktohen në paketën që i konsumon, jo në atë që i implementon.
- Testet janë table-driven, me `t.Run` për çdo rast.
