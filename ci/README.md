# Workflows pendentes

O login atual do `gh` não tem o escopo `workflow`, e o GitHub recusa pushes que
criam arquivos em `.github/workflows/`. Os workflows ficam aqui até lá.

Para ativar: `gh auth refresh -h github.com -s workflow` e depois
`git mv ci/server.yml .github/workflows/server.yml`.
