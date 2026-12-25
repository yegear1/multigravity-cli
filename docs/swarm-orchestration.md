# Orquestração de Swarm Multi-Conta (`multigravity`)

Guia operacional e arquitetural do **Swarm Livre de Conta** (*Account-Agnostic Swarm*) para o `multigravity-cli` e `multigravity-desktop`.

> **Especificação normativa / ADR:** [docs/adr/decisions.md](adr/decisions.md) (`2026-12-25` / `[Spec 06.1]`).
> **Invariantes de segurança e isolamento:** [`.agent/INVARIANTS.md`](../.agent/INVARIANTS.md).
> **Playbook operacional existente (DAG / Waves):** [`skills/multigravity-orchestrator/SKILL.md`](../skills/multigravity-orchestrator/SKILL.md).

---

## 1. Por que um Swarm Livre de Conta?

| Aspecto | `/swarm` nativo (Antigravity) | `dispatch wave` / `plan` (atual) | Swarm Multi-Conta (`[Spec 06.1]`) |
| :--- | :--- | :--- | :--- |
| **Ativação** | Slash command interno (`disable-model-invocation: true`), indisponível no T3 Code via ACP | CLI, REST e MCP (`dispatch_plan`) | CLI, REST/SSE, **MCP (`swarm_*`)** e UI no `multigravity-desktop` |
| **Colaboração** | Contínua (board + `@menções` + wakeup) | DAG / fork-join (batch único) | **Contínua** (board append-only + `@menções` + canais + wakeup) |
| **Escopo de contas** | Preso ao `$HOME`/conta do coordenador | Multi-conta por subtask (`profile: "auto"`) | **Multi-conta por turno** (failover transparente em 429) |
| **Troca de modelo vs conta** | Troca apenas de modelo (`swarm{action:"model"}`) | Rotaciona perfil em `rate_limited` / escala modelo em `verify_failed` | Troca de **conta e/ou modelo** mantendo o membro lógico e o worktree |
| **Memória compartilhada** | `.system_generated/swarm/` na conversa pai | `tasks.json` + diffs em worktree | `<repo>/.multigravity/swarms/<id>/` (`board.jsonl`, `members.json`, `plan.json`) |
| **Detector de stall** | Worker LLM `monitor` (cron a cada 3 min) | Timeout de plano + `CancelTask` | Ticker Go nativo (zero custo de LLM por padrão) |

---

## 2. Arquitetura Ponta a Ponta

A ideia central é **desacoplar o membro lógico do swarm da conta que executa o turno**:

- **Identidade lógica** (`parser`, `verifier`, `ui`, `coordinator`) e **memória compartilhada** (`board.jsonl` + estado do git worktree) ficam no repositório/daemon.
- **Execução e cota** (`dev-a`, `dev-b`, `dev-c`) são recursos efêmeros eleitos dinamicamente a cada wakeup ou retry.

```mermaid
flowchart TD
    User["Usuário / Cliente MCP (T3 Code, Desktop, CLI, Cursor)"]
    UI["multigravity-desktop (Overview · Board · Members · Diff)"]
    Daemon["internal/swarm (Daemon Go: board.jsonl · members.json · plan.json)"]
    Router["internal/quota (SelectEligibleProfilesForModel + cooldown-pool.json)"]
    Gateway["multigravity serve (/v1/chat/completions · /v1/messages)"]
    Dispatch["internal/dispatch (worktree isolado + verify + retry)"]
    PoolA["Perfil A ($HOME isolado)"]
    PoolB["Perfil B ($HOME isolado)"]
    PoolC["Perfil C ($HOME isolado)"]

    User <-->|"REST/SSE ou MCP swarm_*"| Daemon
    UI <-->|"REST + SSE /events"| Daemon
    Daemon -->|"Elege perfil por bucket (gemini/argon/3p)"| Router
    Daemon -->|"Workers OpenAI/Anthropic (claude, opencode, aider)"| Gateway
    Daemon -->|"Workers agy headless (por turno)"| Dispatch
    Gateway -->|"Failover invisível mid-turn"| PoolA
    Gateway -->|"Failover invisível mid-turn"| PoolB
    Dispatch -->|"HOME=perfil + GEMINI_FORCE_FILE_STORAGE=true"| PoolB
    Dispatch -->|"Em 429 -> cooldown + re-eleição"| PoolC
```

### Os 2 Modos de Failover Multi-Conta

1. **Modo Gateway (`profile_policy: "gateway"`) — Failover invisível no meio do turno**
   - Indicado para o **coordenador** e qualquer worker compatível com OpenAI/Anthropic (`claude`, `opencode`, `aider`, `codex`).
   - O agente aponta para o `multigravity serve` local (`http://127.0.0.1:8989`).
   - Se a conta atual retornar HTTP 429 ou esgotar a cota, o gateway troca de conta silenciosamente sem interromper a conversa nem exigir re-injeção de contexto.

2. **Modo Board (`profile_policy: "auto"` ou `"pool_round_robin"`) — Failover na fronteira de turno**
   - Indicado para workers **`agy` headless** (que autenticam via vault próprio + ConnectRPC).
   - A cada wakeup (ou retry por 429), o scheduler elege a melhor conta saudável para o bucket do modelo (`gemini`, `argon` ou `3p`), roda o turno no **mesmo worktree** do membro e grava o resultado de volta em `board.jsonl`.

---

## 3. Isolamento e Segurança: o que é compartilhado vs isolado

| Artefato | Compartilhado entre contas? | Motivo / Invariante |
| :--- | :---: | :--- |
| `board.jsonl` (mensagens, `#seq`, `[done]`) | **Sim** | Fica em `<repo>/.multigravity/swarms/<id>/`; zero credenciais. |
| `members.json` e `plan.json` | **Sim** | Estado lógico dos membros, cursores de leitura e resumo de execução. |
| Git worktree do membro (`workspace_mode: "worktree"`) | **Sim (por membro)** | Permite que a conta substituta continue exatamente do diff parcial existente. |
| `antigravity-oauth-token` / `jetski-standalone-oauth-token` | **NUNCA** | Estritamente isolados em `<profile>/.gemini/` (modo `0600`). |
| `installation_id` e keyring do SO | **NUNCA** | Sempre `HOME` isolado + `GEMINI_FORCE_FILE_STORAGE=true`. |
| `conversations/*.db` | **NUNCA** | Não copiar bancos SQLite de conversa entre contas; a continuidade vem do `board.jsonl`. |
| Tokens CSRF / `Authorization` | **NUNCA** | Redigidos em logs, JSON, SSE e eventos MCP. |

---

## 4. Fluxo Passo a Passo da Orquestração

### Fase 1 — Criação e Planejamento
1. O usuário (ou agente via MCP `swarm_create`) cria o swarm apontando para o repositório alvo (`repo_path`).
2. O coordenador quebra o objetivo em **fatias independentes com caminhos disjuntos** (`paths`).
3. O coordenador registra `plan.json` (`goal`, `tasks`, `threads`) para a aba **Overview** do Desktop (sem precisar gastar um worker LLM `narrator`).
4. Para cada fatia, adiciona um membro com `swarm_add` informando:
   - `name`: papel claro (`parser`, `api`, `ui`, `verifier`), nunca `agent-1`.
   - `brief`: **público e autocontido** (o worker começa frio — deve dizer o que possui, o que não tocar, arquivos `read`, `verify` e critério de pronto).
   - `workspace_mode`: `"worktree"` (ou `"mirror"`) para autores paralelos; `"inherit"` para leitores/verificadores.
   - `model` e `profile_policy`: ex.: `gemini-3.8-flash-low` com `"auto"`.

### Fase 2 — Wakeup e Execução no Pool
1. Um post com `@nome`, `@all` ou `@#canal` entra em `board.jsonl`.
2. O scheduler identifica os membros acordáveis (`waiting` ou `stopped`) que possuem a menção.
3. Antes de disparar `dispatch`:
   - Mapeia `member.model` para o bucket (`gemini`, `argon`, `3p`).
   - Consulta `quota.SelectEligibleProfilesForModel`, ignorando perfis em cooldown (`~/.multigravity/cooldown-pool.json`), abaixo do piso (`1%` absoluto / `15%` para Tier 2/3) ou listados em `exclude_profiles`.
4. Sintetiza o prompt enxuto (limite de **15 KB**):
   - brief original (`#brief_seq`),
   - delta de mensagens não lidas relevantes (citando `#seq` anteriores),
   - slices `Read: arquivo:inicio-fim` (ou outline AST),
   - `git status --short` + resumo do diff atual do worktree,
   - tail de erro anterior (`<= 1000` bytes) se for retry.
5. Dispara o runner isolado (`HOME` da conta eleita + `GEMINI_FORCE_FILE_STORAGE=true`) e registra `profile`, `model` e `task_id` no campo `execution` da resposta postada.

### Fase 3 — Tratamento de Falhas e Failover Automático

```mermaid
flowchart LR
    Run["Turno do Worker (perfil A)"] --> Check{"Resultado"}
    Check -->|"completed"| Post["Posta no board.jsonl (@próximo [done])"]
    Check -->|"rate_limited (429 / RESOURCE_EXHAUSTED)"| CD["Grava cooldown no perfil A (ParseQuotaResetDuration)"]
    CD --> Elect["Re-elege perfil B no MESMO modelo"]
    Elect --> Retry1["Retoma turno no mesmo worktree (failover_from: A)"]
    Check -->|"verify_failed"| Esc["EscalateModel + SynthesizeCascadeRetryPrompt"]
    Esc --> Retry2["Novo perfil saudável + tier superior"]
    Check -->|"timeout / empty_diff"| Rec["Tenta verify-on-timeout; senão rota 1x ou alerta @coordinator"]
```

- **Nunca escalar modelo em `rate_limited`:** o problema é cota da conta, não capacidade do modelo. Troca-se apenas o perfil.
- **Sempre persistir cooldown:** `SourceCooldown` em `quota-history.jsonl` + `cooldown-pool.json` evita que outro worker do mesmo swarm caia na mesma conta bloqueada.
- **Rastreabilidade:** toda troca fica salva em `member.account_history` e emitida via SSE `swarm_failover` (ex.: `parser: dev-a → 429 → dev-b`).

### Fase 4 — Monitoramento Anti-Stall
- Um ticker Go interno no `internal/swarm` verifica a cada **60 s** (zero tokens de LLM):
  - **Stall coletivo:** todos os membros vivos estão `waiting`/`stopped`, existem menções não respondidas ou tarefas abertas e o swarm não recebeu `[done]`.
  - **Worker travado:** membro em `working` sem atualização de log/transcript por mais de **10 min**.
- Ao detectar stall, posta uma mensagem `kind: "system"` com `[stall]` direcionada a `@coordinator` (citando os `#seq` relevantes) e atualiza a UI via SSE.
- **Sem spam:** repete o alerta apenas se o estado mudar ou após ~10 min (máximo 3 alertas para o mesmo stall).

### Fase 5 — Verificação, Merge e Encerramento
1. O autor conclui postando `@verifier [done] <resumo>` (ou `@coordinator [done] ...` quando não há próximo estágio).
2. O `verifier` (em `workspace_mode: "inherit"`, somente leitura) roda os testes cruzados, audita o diff contra o contrato e reporta defeitos por `@nome` ao autor (nunca edita arquivos de produto).
3. Quando aprovado, o coordenador (ou o usuário no Desktop) aplica cada worktree via `swarm_apply` / `POST /api/v1/swarms/{id}/members/{name}/apply`:
   - roda validação (`verify`) antes de aplicar,
   - limpa o worktree e a branch efêmera (`multigravity/*`),
   - publica `[done] <resumo final>` sem `@` no board para encerrar o monitor.

---

## 5. Regras de Ouro de Economia de Cota e Tokens

1. **`@nome` é campainha, nunca CC:** cada `@menção` acorda um worker e consome um turno. Em pipelines `autor → verificador → integrador`, marque apenas quem deve agir em seguida.
2. **Use `#seq` em vez de copiar relatórios:** escreva `@verifier revise #12 e #14`, nunca cole o relatório inteiro de um worker dentro da mensagem de outro.
3. **Respeite os canais em swarms grandes (> 8 workers):** trabalho de área vai para `#parser`, `#ui`, etc.; `main` fica apenas para decisões transversais e entregas finais.
4. **Dorme barato:** `swarm_wait` bloqueia no lado do servidor Go sem consumir tokens do modelo enquanto nada menciona o membro.
5. **Kill é permanente:** não use `swarm_kill` como pausa — um membro em `waiting` custa zero. Antes de matar um autor com mudanças, aplique/integre o worktree.
6. **Não duplique arquivos:** dois autores nunca devem editar o mesmo arquivo em paralelo. Se houver acoplamento inevitável, serialize ou use `workspace_mode: "worktree"` com revisão/merge explícito.

---

## 6. Exemplo Prático (via MCP, sem precisar de `/swarm`)

```text
1. swarm_create {
     title: "Refatorar autenticação e cobrir com testes",
     repo_path: "/home/user/projeto",
     default_model: "gemini-3.8-flash-low",
     profile_policy: "auto"
   }
   → { swarm_id: "swm-20261225-a1b2c3" }

2. swarm_add {
     swarm_id: "swm-20261225-a1b2c3",
     name: "auth",
     workspace_mode: "worktree",
     paths: ["internal/auth/service.go"],
     verify: "go test ./internal/auth",
     brief: "Refatore ValidateToken em internal/auth/service.go mantendo a assinatura pública. Poste @verifier [done] com o resumo."
   }

3. swarm_add {
     swarm_id: "swm-20261225-a1b2c3",
     name: "verifier",
     role: "verifier",
     workspace_mode: "inherit",
     brief: "Aguarde @verifier [done] do auth, revise o diff, rode go test ./... e poste @coordinator [done] ou @auth com defeitos."
   }

4. swarm_wait { swarm_id: "swm-20261225-a1b2c3", since: 2, mentions_only: true }
   → Acorda quando o verifier marcar @coordinator [done] — mesmo que auth tenha
     trocado de dev-a para dev-b após um 429 no meio do caminho.

5. swarm_apply { swarm_id: "swm-20261225-a1b2c3", name: "auth" }
6. swarm_post  { swarm_id: "swm-20261225-a1b2c3", text: "[done] Refatoração aplicada e testes passando." }
```

---

## 7. Roteiro de Implementação Sugerido

| Fase | Escopo | Entregável principal |
| :--- | :--- | :--- |
| **Fase 1** | Core (`internal/swarm`) | Tipos, store atômico (`board.jsonl`, `members.json`, `plan.json`), parser de `@menções`/`@#canais` e testes unitários |
| **Fase 2** | Scheduler & Failover | Fila de wakeup, integração com `SelectEligibleProfilesForModel` + `cooldown-pool.json`, síntese de prompt enxuto, rotação em `rate_limited`, escalonamento em `verify_failed` e monitor anti-stall |
| **Fase 3** | API, MCP & CLI | `internal/server/routes_swarm.go` (`registerPair` + SSE), `internal/mcp/tools_swarm.go` e `internal/cmd/swarm.go` |
| **Fase 4** | Desktop (`desktop/`) | Aba **Swarm** com Overview (`plan.json`), Board (`#seq` clicável), Members (badge de **conta ativa + histórico de failover**) e ação de Apply/Diff |
