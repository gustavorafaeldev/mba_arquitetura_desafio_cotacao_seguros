# Evidências — como reproduzir

Docker Desktop precisa estar **em execução** (`docker ps` sem erro).

## Relatório "antes" (baseline do starter)

O código medido aqui estava no commit inicial `cbc3c1e`. Para gerar o **antes** sem reverter a entrega:

```bash
git worktree add /tmp/cotacao-antes cbc3c1e
cd /tmp/cotacao-antes
make down && make reproduce | tee relatorio-antes.txt
cp relatorio-antes.txt <seu-fork>/docs/evidencias/relatorio-antes.txt
```

## Relatório "depois"

Na branch `main` com a solução:

```bash
make down && make reproduce | tee docs/evidencias/relatorio-depois.txt
```

## Gráficos Prometheus (janela `[5m]`)

- Estado do breaker: `quotation_circuit_breaker_state`
- Transições: `rate(quotation_circuit_breaker_transitions_total[5m])`
- Hit rate cache: `sum(rate(quotation_cache_lookups_total{result="hit"}[5m])) / sum(rate(quotation_cache_lookups_total[5m]))`
- p95 POST /quotes: `histogram_quantile(0.95, sum(rate(http_server_request_duration_seconds_bucket{http_route="/quotes"}[5m])) by (le))`

Capturar **durante** a execução de `make load` (ambiente de pé). Salvar PNG + arquivo `.promql.txt` com a consulta ao lado.

## Jaeger

- Trace com breaker aberto: filtrar `partner.circuit_breaker.short_circuit=true`, export JSON.
- Trace servido de cache: filtrar `quotation.cache.hit=true`, sem spans HTTP de saída às parceiras.

## Testes

Saída completa em `make-test.txt` (gerada com `make test`).