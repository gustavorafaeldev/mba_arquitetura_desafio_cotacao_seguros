# SAD — Prumo Cota (pós-intervenção de resiliência)

**Versão:** 1.0  
**Autor:** Gustavo Rafael (entrega desafio MBA Arquitetura)  
**Escopo da implementação (PoC):** circuit breaker + timeout na fronteira (`internal/partner`), cache Redis por parceira e fallback parcial na agregação (`internal/quotation/service.go`), telemetria de negócio em `internal/resilience/metrics.go`.

---

## 1. Introdução

### 1.1 Propósito

Este documento sustenta a decisão de investir em **proteção na fronteira com seguradoras**, **cache com isolamento por corretora** e **resposta degradada auditável**, em vez de aceitar que a disponibilidade da plataforma seja o produto da disponibilidade das três parceiras em série. Leitores: CTO (TCO e payback), operações (alertas e runbook) e DPO/auditoria (rastreio cache/fallback).

### 1.2 Escopo

| Dentro | Fora (citado, não implementado no PoC) |
|--------|----------------------------------------|
| `POST /quotes`, três mocks em `cmd/partner-mock/` | Retry com backoff, bulkhead, fila, rate limit, K8s |
| Cache efêmero Redis (`docker-compose.yml` → `redis`) | Persistência de auditoria SUSEP (custo na §8) |
| Breaker + timeout em `internal/partner/protected.go` | Paralelização da agregação (bônus) |
| Instrumentação OTel já iniciada em `internal/platform/telemetry.go` | UI, billing, CRM corretora |

### 1.3 Restrições (impostas)

- Go 1.25, Compose v2, Redis, OpenTelemetry → Collector → Jaeger/Prometheus (ver `docker-compose.yml`, `deploy/otel/collector.yaml`).
- Mocks e perfis de parceira **inalterados** (`cmd/partner-mock/`, variáveis `PARTNER_*` no compose).
- Prêmio apenas de parceira ou cache rastreável; chave de cache **obrigatória** com `tenant_id`.
- Sem CPF/placa/`quote_id` em rótulos de métrica ou span.

### 1.4 Decisões (deste SAD)

| Parâmetro | Valor | Onde |
|-----------|-------|------|
| TTL cache | **3600 s** (1 h) | `CACHE_TTL_SECONDS`, `internal/platform/config.go` |
| Timeout HTTP parceira | **2500 ms** | `PARTNER_HTTP_TIMEOUT_MS`, `internal/partner/client.go` |
| Breaker: falhas consecutivas | **5** | `BREAKER_CONSECUTIVE_FAILURES`, `internal/resilience/breaker.go` |
| Breaker: aberto | **10 s** | `BREAKER_OPEN_TIMEOUT_SECONDS` |
| Half-open: máx. requisições | **2** | `BREAKER_HALF_OPEN_MAX_REQUESTS` |
| Escopo breaker | **1 por parceira** | `internal/resilience/breaker.go` |
| Biblioteca breaker | **github.com/sony/gobreaker v1.0.0** | `go.mod` |
| Fallback | **Resposta parcial** + proveniência | `internal/quotation/request.go`, `service.go` |

### 1.5 Pressupostos

| ID | Valor | Origem | Se falso |
|----|-------|--------|----------|
| P-01 | **30%** das cotações repetem o mesmo risco (mesma corretora) em até **1 h** | Benchmark corretoras médias (enunciado §cenário) | Hit rate real ↓; payback do cache na §8 vira negativo |
| P-02 | Parceiras mantêm janela de honra comercial **24 h** | Contrato Prumo (enunciado) | TTL cache precisa cair; risco de cotação não honrada na venda |
| P-03 | **120.000** cotações/dia útil, **3** consultas/cotação, **R$ 0,04**/consulta | Enunciado | Toda planilha de custo parceiro na §8 recalcula |

---

## 2. Visão geral da arquitetura

### 2.1 C4 — Nível 1 (contexto, depois)

```mermaid
C4Context
  title Prumo Cota — contexto (depois da intervenção)

  Person(broker, "Corretor", "Cota risco auto via integração")
  System(prumo, "Prumo Cota", "Agrega prêmios; cache, breaker, fallback")
  System_Ext(slow, "partner-slow", "Seguradora mock")
  System_Ext(flaky, "partner-flaky", "Seguradora mock 40% 503")
  System_Ext(deg, "partner-degrading", "Seguradora mock degrada sob carga")

  Rel(broker, prumo, "POST /quotes, X-Tenant-Id, JSON")
  Rel(prumo, slow, "HTTP/JSON prêmio")
  Rel(prumo, flaky, "HTTP/JSON prêmio")
  Rel(prumo, deg, "HTTP/JSON prêmio")
```

### 2.2 C4 — Nível 2 (contêineres, antes)

```mermaid
C4Container
  title Antes — contêineres (starter)

  Person(broker, "Corretor")
  Container(api, "quotation-api", "Go", "Série, sem timeout, 502 se 1 falha")
  Container(redis, "redis", "Redis", "Subia, não usado")
  Container(otel, "otel-collector", "OTel", "Traces + métricas")
  Container(jaeger, "jaeger", "Jaeger", "Traces")
  Container(prom, "prometheus", "Prometheus", "Métricas")
  Container(slow, "partner-slow", "Go mock", "9001")
  Container(flaky, "partner-flaky", "Go mock", "9002")
  Container(deg, "partner-degrading", "Go mock", "9003")

  Rel(broker, api, "HTTP")
  Rel(api, slow, "HTTP série")
  Rel(api, flaky, "HTTP série")
  Rel(api, deg, "HTTP série")
  Rel(api, otel, "OTLP gRPC")
  Rel(otel, jaeger, "traces")
  Rel(otel, prom, "métricas scrape")
```

### 2.3 C4 — Nível 2 (contêineres, depois)

```mermaid
C4Container
  title Depois — contêineres (PoC)

  Person(broker, "Corretor")
  Container(api, "quotation-api", "Go", "Breaker, cache, fallback parcial")
  Container(redis, "redis", "Redis", "Cache por parceira + tenant")
  Container(otel, "otel-collector", "OTel", "")
  Container(jaeger, "jaeger", "Jaeger", "")
  Container(prom, "prometheus", "Prometheus", "")
  Container(slow, "partner-slow", "Go mock", "")
  Container(flaky, "partner-flaky", "Go mock", "")
  Container(deg, "partner-degrading", "Go mock", "")

  Rel(broker, api, "HTTP")
  Rel(api, redis, "GET/SET TTL 3600s")
  Rel(api, slow, "HTTP + timeout 2,5s + breaker")
  Rel(api, flaky, "HTTP + breaker")
  Rel(api, deg, "HTTP + timeout + breaker")
  Rel(api, otel, "OTLP + métricas negócio")
  Rel(otel, jaeger, "traces")
  Rel(otel, prom, "scrape")
```

### 2.4 Delta

- **Acrescenta:** uso de Redis; `internal/resilience` (breaker + métricas); `internal/partner/protected.go`; campos `degraded` e `provenance` na resposta.
- **Muda:** falha de uma parceira não aborta as demais; timeout evita espera infinita; breaker **não chama** parceira aberta.
- **Mantém:** agregação em **série** (testes `TestQuoteCallsThePartnersSerially`); mocks intactos.

### 2.5 A quem serve

Corretoras multi-tenant com SLA de cotação percebida; Prumo reduz custo variável de consulta (§8) sem fabricar prêmio.

---

## 3. Requisitos

### 3.1 Funcionais

| ID | Requisito (testável) |
|----|----------------------|
| RF-01 | `POST /quotes` sem `X-Tenant-Id` → 400 (`internal/quotation/handler.go`) |
| RF-02 | Resposta agrega cotações ordenadas por `premium_cents` ascendente |
| RF-03 | Corretora desconhecida → 403 sem chamar parceiras |
| RF-04 | Toda cotação exibida permanece auditável (origem em `provenance`) — **novo** |
| RF-05 | Cliente distingue cotação degradada via `degraded=true` e `provenance[].source` — **novo** |
| RF-06 | Com zero parceiras disponíveis (live+cache) → 503 mensagem de negócio — **novo** |

### 3.2 Não funcionais

| ID | Requisito | Métrica | Hoje (starter, ver nota) | Alvo (PoC) | Medição | Por que |
|----|-----------|---------|--------------------------|------------|---------|---------|
| RNF-01 | Latência cotação sob carga | p95 `POST /quotes` | **8,00 s** (`docs/evidencias/relatorio-antes.txt`, carga 200×50) | **< 3,0 s** — medido **205 ms** no depois | Prometheus `http_server_request_duration_seconds` + relatório loadgen | Corretor com cliente na linha |
| RNF-02 | Taxa de sucesso HTTP 2xx sob carga | % sucesso load 200 req | **60%** (119/200) | **≥ 85%** — medido **100%** (200/200) | `docs/evidencias/relatorio-depois.txt` | Menos 502 total |
| RNF-03 | Disponibilidade percebida | % respostas com ≥1 prêmio | **60%** (tudo-ou-nada) | **≥ 95%** — medido **100%** | Relatório loadgen (HTTP 200 com `degraded` permitido) | Fallback parcial |
| RNF-04 | Custo parceiro | consultas compradas/dia | 360.000 (sem cache) | ≤ 252.000 @30% hit (§8) | `quotation_cache_lookups_total` + modelo | Margem bruta |
| RNF-05 | Isolamento tenant cache | colisão chave entre corretoras | N/A (sem cache) | **0** incidentes | `PartnerCacheKey` + teste `TestPartnerKeyIncludesTenant` | LGPD |

**Nota:** coluna "hoje" do starter deve ser preenchida com saída **local** de `make reproduce` no commit `cbc3c1e` (ver `docs/evidencias/README.md`). Valores do roteiro são referência, não evidência.

---

## 4. Detalhamento

### 4.1 Circuit breaker (decisão D-01)

**Contexto:** `partner-flaky` falha 40% com rajada determinística (seq. 49–57); `partner-degrading` não falha mas estoura latência; sem timeout o breaker nunca vê degradação lenta.

**Opções:** (A) breaker global — descartado (uma parceira derruba todas). (B) breaker por `(tenant, parceira)` — descartado (memória × tenants, flapping isolado por corretora não muda custo parceiro). (C) **1 breaker por parceira** — escolhido.

**Escolha:** `gobreaker` com `ReadyToTrip` em **5 falhas consecutivas** (abre até req. 42 no smoke de 5-falhas — `make smoke`), `Timeout` **10 s**, `MaxRequests` **2** em half-open. Timeout HTTP **2500 ms**; estouro conta como falha (erro `Client.Timeout` → contador consecutivo). Estado aberto: **sem** chamada HTTP (`internal/resilience/breaker.go` → `ErrCircuitOpen`).

**Consequências ruins:** breaker em memória do processo; réplicas não compartilham estado; meia-abertura pode deixar passar 503 e reabrir.

### 4.2 Cache (decisão D-02)

**Contexto:** 360k consultas/dia × R$ 0,04; recotação na mesma conversa.

**Opções:** (A) cache agregado da cotação completa — descartado (invalida tudo se uma parceira mudar). (B) **cache por parceira** — escolhido (fallback fino, sobrevive parcial).

**Chave (literal):**

`prumo:quote:v1:{tenant_id}:{partner}:{plate}:{document}:{birth_year}:{coverage}:{vehicle_year}:{value_cents}`

Implementação: `internal/quotation/cache_key.go` (`PartnerCacheKey`).

**TTL:** **3600 s** — abaixo do teto comercial 24 h (P-02); alinhado a P-01 (recotação na hora). Entrada expira sozinha no Redis efêmero do compose.

**Política:** hit → serve sem HTTP (span `quotation.cache.hit`); miss → live + SET; falha live → tenta GET stale (mesma chave) como fallback; breaker aberto → não compra consulta se cache vazio → `source: unavailable`.

**Consequências ruins:** duas requisições concorrentes podem gravar prêmios diferentes (citado, fora do PoC); só TTL invalida.

### 4.3 Fallback (decisão D-03)

**Contexto:** `service.go` original abortava com 502 (`TestOnePartnerDown`).

**Opções:** (A) somente cache anterior — (B) recusa explícita se <3 — (C) **parcial + proveniência** — escolhido.

**Contrato:** `degraded`, `missing_partners_count`, `provenance[]` com `source` ∈ {`live`,`cache`,`unavailable`}, `cache_age_ms` quando cache.

**Consequências:** corretora pode vender com 2 de 3 preços; produto deve aceitar (decisão de negócio).

### 4.4 Hospedagem (decisão D-04)

**Contexto:** a Prumo é **operadora** LGPD: cada `POST /quotes` carrega CPF, ano de nascimento e placa, e o contrato com a corretora (controladora) exige minimização, prazo de descarte e **proibição de uso cruzado** entre tenants. A SUSEP exige que toda cotação **apresentada** seja auditável (seguradora, prêmio, corretora, instante), retida **5 anos** e **não regravável** — inclusive quando a resposta veio de cache ou fallback. Residência, retenção e segregação decidem onde a plataforma roda; o PoC continua no Compose local (`docker-compose.yml`), sem custo cloud.

**Opções consideradas:**

| Opção | Motivo regulatório | Motivo financeiro | Destino |
|-------|--------------------|-------------------|---------|
| (A) Cloud pública **fora** do Brasil | Transferência internacional de CPF/placa; DPA e cláusulas de transferência mais pesados para a operadora | Região mais barata em alguns SKUs | **Descartada** |
| (B) **On-premise** no datacenter da Prumo | Residência e custódia física máximas; a Prumo controla disco, backup e acesso | Capex de racks, storage WORM próprio, plantão 24/7 e DR secundário também on-prem; o time atual é 0,5 FTE SRE (§8.5) | **Descartada** |
| (C) **Cloud pública em região Brasil** (ex.: `sa-east-1` / equivalente com residência BR e DPA) | Dados, Redis, backups e acervo SUSEP na mesma região BR; subprocessador sob DPA; segregação lógica por `tenant_id` na chave de cache | Opex previsível; Redis gerenciado e object storage com retenção legal cabem na planilha da §8.3–8.4 | **Escolhida** |

**Escolha única:** produção da `quotation-api`, do Redis de cache e do acervo de auditoria SUSEP em **cloud pública com região no Brasil**. Cache Redis **dedicado** a este produto (não compartilhado com outros sistemas da Prumo). Chave com `tenant_id` (D-02) permanece a barreira de segregação LGPD. Object storage da mesma região com retenção legal / WORM para as cotações apresentadas (proposta da §8.4; o PoC ainda não persiste esse acervo).

**Por que SUSEP fecha em cloud BR:** retenção de 5 anos imutável pede storage com versionamento e bloqueio de regravação, backup e RPO **0** do acervo (CD-03). Em cloud BR isso é serviço gerenciado na mesma jurisdição; em on-premise a Prumo teria de operar WORM, fita/cópia off-site e o segundo sítio sozinha, com 0,5 FTE.

**Por que LGPD fecha em cloud BR:** CPF e placa **não saem do território nacional**; o provedor entra como subprocessador com DPA; o Redis de cache expira em 3600 s (minimização e descarte); a chave impede que a corretora B leia o que a A cotou. On-premise também cumpriria residência, mas a superfície de incidente (disco, backup, acesso físico) ficaria inteira no time atual.

**Consequências ruins (o que se perde com cloud BR):**

- A Prumo **abre mão da custódia física** dos discos: um incidente de configuração (bucket público, região errada, IAM amplo) vira incidente LGPD com dever de notificar a ANPD, mesmo com o dado “no Brasil”.
- Entra um **subprocessador** a mais: DPA, auditoria do provedor e dependência do SLA dele para RTO de 4 h (CD-03).
- Custo vira **opex recorrente** e há risco de lock-in em Redis gerenciado e object storage; sair exige reexportar 5 anos de cotações.
- A escolha abre mão do isolamento físico de um rack próprio: o Redis e o acervo SUSEP compartilham a infraestrutura do provedor, com segregação só por conta, rede e IAM.
- O cache continua efêmero e multi-tenant no mesmo Redis: a segregação entre corretoras é **lógica** (`tenant_id` na chave).

### 4.5 Limites conhecidos (não resolvidos)

| Limite | Gatilho | Efeito na corretora |
|--------|---------|---------------------|
| L-01 Sem limite de concorrência por parceira | `LOADGEN` > 50 VUs | `partner-degrading` afunda; timeouts disparam breakers |
| L-02 Breaker em RAM por réplica | N réplicas atrás LB | Uma réplica abre, outra ainda compra consultas |
| L-03 Invalidação só TTL | Mudança comercial intra-hora | Prêmio desatualizado até 3600 s |
| L-04 Sem fair-share entre tenants | Uma corretora em campanha | Latência para outras na mesma API |

### 4.6 C4 — Nível 3 (fatia implementada)

Fatia protegida: `internal/quotation` + `internal/partner` + `internal/cache` + `internal/resilience`. Toda seta diz o que trafega e por qual tecnologia.

```mermaid
flowchart TB
  broker(["Corretor<br/><i>pessoa</i>"])

  subgraph quotation_api["quotation-api · contêiner · Go 1.25"]
    H["handler.go<br/><i>componente · HTTP</i>"]
    S["service.go aggregate<br/><i>componente</i>"]
    CK["cache_key.go PartnerCacheKey<br/><i>componente</i>"]
    RS["cache/quote_cache.go<br/><i>componente</i>"]
    PC["protected.go + client.go<br/><i>componente</i>"]
    BR["resilience/breaker.go<br/><i>componente · gobreaker</i>"]
    MT["resilience/metrics.go<br/><i>componente · OTel SDK</i>"]
  end

  Redis[("redis<br/><i>contêiner · Redis 7</i>")]
  Slow["partner-slow<br/><i>sistema externo · mock</i>"]
  Flaky["partner-flaky<br/><i>sistema externo · mock</i>"]
  Deg["partner-degrading<br/><i>sistema externo · mock</i>"]
  OTel["otel-collector<br/><i>contêiner · OTel</i>"]

  broker -- "cotação do risco<br/>HTTP/JSON · POST /quotes · X-Tenant-Id" --> H
  H -- "tenant_id + Request<br/>chamada Go in-process" --> S
  S -- "tenant, parceira, placa, CPF, risco<br/>chamada Go in-process" --> CK
  CK -- "chave prumo:quote:v1:tenant:...<br/>string Go" --> S
  S -- "GET/SET Entry JSON da cotação<br/>chamada Go in-process" --> RS
  RS -- "GET/SET chave + JSON · TTL 3600s<br/>Redis RESP/TCP · go-redis" --> Redis
  S -- "consulta prêmio se cache miss<br/>chamada Go in-process" --> PC
  PC -- "Allow / falha / sucesso<br/>chamada Go in-process" --> BR
  BR -- "transição closed/open/half_open<br/>callback Go in-process" --> MT
  PC -- "latência da consulta<br/>chamada Go in-process" --> MT
  S -- "hit ou miss do cache<br/>chamada Go in-process" --> MT
  PC -- "pedido de prêmio<br/>HTTP/JSON · timeout 2500 ms" --> Slow
  PC -- "pedido de prêmio<br/>HTTP/JSON · timeout 2500 ms" --> Flaky
  PC -- "pedido de prêmio<br/>HTTP/JSON · timeout 2500 ms" --> Deg
  MT -- "gauges, counters, histogramas<br/>OTLP gRPC" --> OTel
  H -- "span POST /quotes<br/>OTLP gRPC · OTel SDK" --> OTel
  S -- "span quotation.aggregate · cache.hit<br/>OTLP gRPC · OTel SDK" --> OTel
  PC -- "span partner.Quote · short_circuit<br/>OTLP gRPC · OTel SDK" --> OTel
```

---

## 5. Implementação

| Mecanismo | Arquivo |
|-----------|---------|
| Timeout HTTP | `internal/partner/client.go` — `NewClient(timeout)` |
| Breaker + curto-circuito | `internal/partner/protected.go`, `internal/resilience/breaker.go` |
| Cache Redis | `internal/cache/quote_cache.go`, chave em `internal/quotation/cache_key.go` |
| Agregação + fallback | `internal/quotation/service.go` |
| Config | `internal/platform/config.go` |
| Boot | `cmd/quotation-api/main.go` |
| Compose env | `docker-compose.yml` (`REDIS_URL`, `CACHE_TTL_SECONDS`, breaker vars) |

Testes determinísticos: `internal/resilience/breaker_test.go`, `internal/quotation/fallback_cache_test.go`, `internal/cache/quote_cache_test.go`.

**Onde roda:** produção em **cloud pública com região no Brasil** (decisão D-04, §4.4): API, Redis de cache e acervo SUSEP na mesma região, Redis dedicado a este produto. O PoC desta entrega roda no Compose local. On-premise e cloud fora do Brasil foram descartados em D-04.

---

## 6. Operação

### 6.1 Alertas

| ID | Métrica | Limiar | Ação |
|----|---------|--------|------|
| A-01 | `quotation_circuit_breaker_state{partner="partner-flaky"} == 1` | > 2 min | Runbook RB-01; checar parceira; comunicar degradado |
| A-02 | `rate(quotation_cache_lookups_total{result="miss"}[5m]) / rate(quotation_cache_lookups_total[5m])` | > 0,85 | Redis/memória; validar TTL; escalar infra |
| A-03 | `histogram_quantile(0.95, rate(http_server_request_duration_seconds_bucket{http_route="/quotes"}[5m]))` | > 3 s | Ver L-01; considerar bulkhead (fora escopo) |

### 6.2 Runbook RB-01 — Parceira indisponível / breaker aberto

1. **Sintoma:** alerta A-01 ou aumento de `degraded=true` nas respostas.
2. **Confirmar:** Jaeger — spans com `partner.circuit_breaker.short_circuit=true`; Prometheus — `quotation_circuit_breaker_transitions_total`.
3. **Mitigar:** nenhuma ação manual no breaker (auto half-open 10 s); garantir Redis saudável para cache stale.
4. **Comunicar:** suporte avisa corretoras se `missing_partners_count > 0` persistir > 15 min.
5. **Escalonar:** SRE → fornecedor parceira; CTO se custo consulta/minuto > baseline 20% (cache miss alto).

### 6.3 Mudança de TTL

Proposta em RFC → revisão DPO (LGPD retenção) + comercial (honra 24 h) → alterar `CACHE_TTL_SECONDS` no compose/K8s manifest → deploy janela baixa → validar hit rate 24 h via `quotation_cache_lookups_total`.

---

## 7. Recuperação de desastres

Classes: (C1) cache efêmero, (C2) cotações apresentadas (auditoria futura), (C3) config/segredos.

| Cenário | Efeito cliente | Custo degradado | Volta |
|---------|----------------|-----------------|-------|
| CD-01 Redis perdido | Só live+breaker; latência ↑; mais 502 se sem fallback cache | +100% consultas parceiro até Redis voltar | Subir `redis`; cache reaquece; RTO **15 min**, RPO **0** (cache recriável) |
| CD-02 Parceira fora 6 h | Parcial 2/3; `unavailable` na proveniência | Receita ainda possível; imagem comercial | Aguardar parceira; breaker oscila; RTO depende terceiro |
| CD-03 Perda site/região | Indisponibilidade total API | Zero receita cotação | DR secundário BR; RTO **4 h**, RPO auditoria **0** (WAL futuro, proposta) |

---

## 8. Tecnologias, custos e pessoal

### 8.1 Stack PoC

Go 1.25, Redis 7, OTel SDK (`internal/platform/telemetry.go`), Prometheus/Jaeger via Collector, `sony/gobreaker`.

### 8.2 Custo variável parceiro (mensal, 22 dias úteis)

Consultas/mês = 120.000 × 22 × 3 = **7.920.000**

| Cenário | Hit rate (pressuposto) | Consultas compradas | Custo (R$ 0,04) |
|---------|------------------------|---------------------|-----------------|
| Hoje (sem cache) | 0% | 7.920.000 | **R$ 316.800** |
| Com cache (P-01) | 30% | 5.544.000 | **R$ 221.760** |
| Com cache agressivo | 45% | 4.356.000 | **R$ 174.240** |

Receita bruta cotações: 120.000 × 22 × R$ 0,25 = **R$ 660.000**/mês. Economia 30% hit ≈ **R$ 95.040**/mês.

### 8.3 Infra PoC / produção inicial

| Item | Ano 1 (estimativa) |
|------|---------------------|
| 2× VM API + Redis gerenciado em cloud BR (D-04) | R$ 48.000 |
| Observabilidade (retenção 30d métricas) | R$ 12.000 |

### 8.4 Auditoria (proposta, não implementada)

Cotações apresentadas/mês = 120.000 × 22 = **2.640.000**  
Custo armazenamento imutável ~R$ 0,002/cotação/mês → **R$ 5.280/mês** (ano 1) crescendo linear; ano 5 ~**R$ 26.400/mês** (5 anos retenção acumulada).

### 8.5 Pessoal

0,5 FTE SRE (alertas §6) + 0,25 FTE dev manutenção — já dentro do time plataforma.

### 8.6 Payback

Investimento engenharia PoC ~10–12 h + infra ano 1; economia parceiro @30% hit **~R$ 1,14 M/ano** → payback **< 1 mês** se P-01 válido.

---

## Referências cruzadas

- Requisitos RNF-01..05 → mecanismos §4 → arquivos §5 → alertas §6 → DR §7 → custos §8.
- D-04 (cloud BR) → §5 “onde roda” → §7 CD-03 (DR secundário BR) → §8.3 (Redis gerenciado BR).
- Evidências de carga: `docs/evidencias/` e README do processo na raiz.
