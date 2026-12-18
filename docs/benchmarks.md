# Benchmarks

Numbers without method are marketing. Every result here states how it was
measured so anyone can reproduce it.

## Micro-benchmarks
```bash
make bench                     # writes bench.txt
make bench-compare BASE=main   # benchstat: this branch vs main
```

| Benchmark | What it measures |
|---|---|
| `BenchmarkHealthz` | Full request path (recover → log → mux → handler) for the cheapest endpoint |

## Results

<!-- Fill in when a release changes performance, or before claiming a
     comparison with an alternative. Keep old rows; they show the trend. -->

| Version | Machine | Go | Benchmark | ns/op | B/op | allocs/op |
|---|---|---|---|---|---|---|
| | | | | | | |

## Comparisons with alternatives

<!-- Only with a reproducible setup: same machine, same workload, versions
     pinned, scripts committed under scripts/bench/. State where the
     alternative wins too. -->
