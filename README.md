# Prumo Cota — entrega (resiliência na cotação)

Documento de arquitetura: **[docs/sad.md](docs/sad.md)**  
Evidências (carga, PromQL, Jaeger): **[docs/evidencias/](docs/evidencias/)**  
Enunciado original: **[docs/enunciado.md](docs/enunciado.md)**

## Coração da solução

A API deixou de ser refém da pior parceira naquele instante: cada seguradora tem **circuit breaker próprio** e **timeout de 2,5 s** na fronteira (`internal/partner/protected.go`), de modo que circuito aberto **não gera HTTP** (economia de R$ 0,04 e latência). A agregação consulta Redis com chave **isolada por corretora** antes de comprar consulta; se a parceira falha, devolvemos **resposta parcial** com `degraded` e `provenance` em vez de 502, usando cache stale quando existir. O custo foi complexidade operacional (estado do breaker por réplica) e honestidade ao corretor sobre prêmios incompletos ou em cache.

## Subir e reproduzir

Pré-requisitos: Docker Desktop em execução, Go 1.25.

```bash
make up          # ambiente completo
make ps          # saúde dos 8 serviços
make reproduce   # baseline 10 + carga 200 (50 em voo)
make test        # suíte Go
make smoke       # breaker abre com perfil partner-flaky (sem Docker)
```

Variáveis principais (ver `docker-compose.yml`): `CACHE_TTL_SECONDS=3600`, `PARTNER_HTTP_TIMEOUT_MS=2500`, `BREAKER_CONSECUTIVE_FAILURES=5`, `BREAKER_OPEN_TIMEOUT_SECONDS=10`.

Chave de cache (prosa): `prumo:quote:v1:{tenant_id}:{partner}:{placa}:{cpf}:{ano_nascimento}:{cobertura}:{ano_veiculo}:{valor_centavos}` — implementada em `internal/quotation/cache_key.go`.

## Implementado vs proposto

| Implementado (PoC) | Proposto no SAD, fora do PoC |
|--------------------|------------------------------|
| Breaker por parceira (gobreaker) | Breaker compartilhado entre réplicas (Redis) |
| Cache Redis por parceira + TTL 1 h | Auditoria SUSEP persistida 5 anos |
| Fallback parcial + proveniência | Paralelização da agregação |
| Métricas e spans de negócio | Bulkhead / rate limit |

## Métricas e atributos de trace

| Nome | Tipo | Labels / atributos |
|------|------|---------------------|
| `quotation_circuit_breaker_state` | Observable gauge | `partner` (0=closed, 1=open, 2=half_open) |
| `quotation_circuit_breaker_transitions_total` | Counter | `partner`, `from_state`, `to_state` |
| `quotation_cache_lookups_total` | Counter | `result` = hit \| miss |
| `quotation_partner_request_duration_seconds` | Histogram | `partner` |
| Trace: `partner.circuit_breaker.short_circuit` | bool span | breaker aberto |
| Trace: `quotation.cache.hit` | bool span | cotação sem ida à parceira |

Não usamos CPF, placa nem `quote_id` em métricas/spans.

## Com o que eu faria diferente

1. Paralelizar as três consultas (bônus) após medir p95 com breaker estável.  
2. Estado de breaker em Redis para coerência multi-réplica.  
3. Fila assíncrona para recotação em background quando só cache stale existir.

## Evidência "antes" e "depois"

Relatórios, PromQL, PNGs e traces Jaeger estão em [`docs/evidencias/`](docs/evidencias/) — catálogo em [`docs/evidencias/README.md`](docs/evidencias/README.md). Antes = commit `cbc3c1e`; depois = esta `main`.

## Fork

Repositório de entrega: **https://github.com/gustavorafaeldev/mba_arquitetura_desafio_cotacao_seguros** (branch `main`).