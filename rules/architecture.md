# Arquitetura do tg-monitor

## Layout

```text
cmd/                 # composição e as flags do binário
core/contracts/      # portas
core/telegram/       # gotd + sessão tdl (bolt)
core/postgres/       # tabela chats, GORM e dbamig
core/model/          # tipos de domínio compartilhados
internal/monitor/    # rodada que grava os chats da sessão
pkgs/module/         # ModuleOptions e Require
```

## Direção de dependência

- `cmd` monta os concretos e inicia o processo.
- `internal/<feature>` depende de portas em `core/contracts`, não de `core/telegram`.
- `core/telegram` implementa as portas de sessão.
- Um feature não importa outro feature. O que é compartilhado fica em `core/` ou `pkgs/`.

## Interfaces primeiro

Antes de uma implementação concreta, declare a porta que o use case precisa. A porta lista só os métodos usados. Método de um fluxo que ainda não existe entra quando esse fluxo existir.

## Módulos

Cada feature em `internal/<nome>` expõe `NewModule(opts)`. `ModuleOptions` carrega as dependências. `Require` falha na montagem se faltar campo obrigatório (panic).

O binário não tem subcomando. A raiz lê `--session` e chama o serviço. A rodada roda na subida. Sem erro, a espera fica entre 30s e 2min, ou entre 1min30s e 2min quando a janela de 30s tem menos de cinco mensagens. Erro consecutivo soma 10s a 30s, com teto de 5min. No terceiro, a espera é de 10min e nenhuma rodada começa nesse intervalo. A rodada seguinte espera a que ainda está em andamento.

## Composição

Só `cmd` liga porta e implementação. Sem container de injeção.

## Erros

Erros de domínio tipados ficam em `core` (ex.: `ErrUnauthorized`). O processo devolve esse erro na saída.
