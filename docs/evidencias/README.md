# Evidências medidas nesta máquina

Cada linha tem **comando ou consulta**, **artefato** e **legenda**. Relatórios são texto; gráficos PNG vêm com o PromQL ao lado. Traces Jaeger também estão em JSON.

Carga padrão nas duas execuções: 10 baseline + 200 com 50 em voo (`loadgen` default).

| # | Evidência | Comando / consulta | Artefato | Legenda |
|---|-----------|--------------------|----------|---------|
| 1 | Relatório **antes** | `docker compose up -d --wait && docker compose run --rm loadgen` no commit `cbc3c1e` | [relatorio-antes.txt](relatorio-antes.txt) | Starter: load **119/200 (60%)**, p95 **8,00 s**, 81× HTTP 502 da partner-flaky. |
| 2 | Relatório **depois** | `docker compose up -d --build --wait && docker compose run --rm loadgen` na `main` | [relatorio-depois.txt](relatorio-depois.txt) | Depois: load **200/200 (100%)**, p95 **205 ms**, vazão 775 req/s. |
| 3 | `make test` | `go test ./...` | [make-test.txt](make-test.txt) | Suíte inteira verde (starter + breaker + cache/fallback). |
| 4 | Trace breaker aberto | Jaeger `partner.circuit_breaker.short_circuit=true` | [jaeger-depois-breaker.json](jaeger-depois-breaker.json) · [jaeger-depois-breaker.png](jaeger-depois-breaker.png) | `partner.Quote` da flaky **sem** `HTTP POST` correspondente; as outras duas parceiras ainda são chamadas. |
| 5 | Trace servido de cache | Jaeger `quotation.cache.hit=true` | [jaeger-depois-cache.json](jaeger-depois-cache.json) · [jaeger-depois-cache.png](jaeger-depois-cache.png) | Cotação em **469 µs**, só `POST /quotes` + `quotation.aggregate`, **zero** span de saída. |
| 6 | Estado do breaker no tempo | PromQL em [promql-breaker-state.promql.txt](promql-breaker-state.promql.txt) · janela **15m** | [breaker-state.png](breaker-state.png) | `partner-flaky`: degrau **0 → 1 (open) → 2 (half_open) → 1 → 0**. |
| 7 | Hit/miss do cache | PromQL em [promql-cache-hit-rate.promql.txt](promql-cache-hit-rate.promql.txt) · janela **15m** | [cache-hit-rate.png](cache-hit-rate.png) | Contador `hit` salta (~580) quando a carga de 5 riscos aquece o Redis; `miss` sobe na recarga com riscos distintos. |
| — | p95 **antes** | [promql-p95-antes.promql.txt](promql-p95-antes.promql.txt) · **10m** | [p95-antes.png](p95-antes.png) | Histograma HTTP sobe a ~8–9 s na janela da carga. |
| — | p95 **depois** | [promql-p95-quotes.promql.txt](promql-p95-quotes.promql.txt) · **15m** | [p95-depois.png](p95-depois.png) | Na carga padrão (cache quente) p95 ~0,2 s; depois ~2,4 s na sequência sem cache (partner-slow). |
| — | Trace lento **antes** | Jaeger Last Hour, longest | [jaeger-antes-trace-lento.json](jaeger-antes-trace-lento.json) · [jaeger-antes-lento.png](jaeger-antes-lento.png) | 8,02 s, **4 spans**, três `HTTP POST` em série. |
| — | Trace erro **antes** | Jaeger, HTTP 502 | [jaeger-antes-trace-erro.json](jaeger-antes-trace-erro.json) · [jaeger-antes-erro.png](jaeger-antes-erro.png) | 1,74 s, **3 spans**: a terceira parceira **não é chamada**; 502. |

O hit rate do gráfico **não** entra na planilha da seção 8 do SAD (pressuposto P-01 = 30% de recotação em 1 h).
