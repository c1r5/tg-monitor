# Arquitetura do tg-feed

## Layout

```text
cmd/                 # Cobra e composição
core/contracts/      # portas
core/telegram/       # gotd + sessão tdl (bolt)
core/model/          # tipos de domínio compartilhados
internal/<feature>/  # módulo de feature (ex.: session)
pkgs/module/         # ModuleOptions e Require
```

## Direção de dependência

- `cmd` monta concretos e registra módulos.
- `internal/<feature>` depende de portas em `core/contracts`, não de `core/telegram`.
- `core/telegram` implementa as portas.
- Um feature não importa outro feature; compartilha só via `core/` ou `pkgs/`.

## Interfaces primeiro

Antes de uma implementação concreta, declare a porta que o use case precisa. A porta lista só os métodos usados. Métodos de fluxos futuros (QR, broker) entram quando o fluxo existir.

## Módulos

Cada feature em `internal/<nome>` expõe `NewModule(opts)` e `Command() *cobra.Command`. `ModuleOptions` carrega as dependências; `Require` falha na montagem se faltar campo obrigatório (panic).

## Composição

Só `cmd` liga porta ↔ implementação. Sem container de DI.

## Erros

Erros de domínio tipados ficam em `core` (ex.: `ErrUnauthorized`). O módulo de feature interpreta esses erros para a saída CLI.
