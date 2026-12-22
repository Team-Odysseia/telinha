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

# App desktop em modo dev (precisa do backend rodando)
desktop:
    cd apps/desktop && pnpm tauri dev

# Build do app desktop (macOS: Telinha.app e .dmg). /usr/bin na frente evita o
# HEAD do Perl (XAMPP) no lugar do `head` que o script do .dmg usa.
desktop-build:
    cd apps/desktop && PATH=/usr/bin:$PATH pnpm tauri build --bundles app,dmg

# E2E do app desktop com a Cloudflare de verdade (faça o desktop-build antes)
e2e-app: db
    TELINHA_E2E_APP=1 pnpm --filter @telinha/web exec playwright test e2e/app.spec.ts
