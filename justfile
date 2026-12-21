# Atalhos do monorepo Telinha. Rode `just` para listar.

default:
    @just --list

# Sobe o Postgres 18 local e espera ficar pronto
db:
    docker compose up -d --wait db

# Roda o backend Go (lê apps/server/.env)
server:
    cd apps/server && go run ./cmd/telinha

# Roda o site em modo dev (http://localhost:5173)
web:
    pnpm --filter @telinha/web dev

# Testes unitários: Go + Vitest
test:
    cd apps/server && go test -race ./...
    pnpm --filter @telinha/web test

# Testes E2E do site em Chrome e Firefox (sobe o banco antes)
e2e: db
    pnpm --filter @telinha/web e2e
