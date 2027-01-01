[← User guide](README.en.md) · [简体中文](PERFORMANCE.md)

# Relayouter and Magpie benchmarks

These tests compare Relayouter 0.1.0 with default and lightweight Magpie v0.1.8124 on the same Windows PC. Each trial uses a fresh directory with the same synthetic requests. GPU rendering stays enabled and launch order rotates.

- **Open Usage.** Measure the first match for today's count, then the match at its final position. Indexing progress can shift the count down.
- **Open from the tray.** Time the first screen match separately from the first response to a system message.
- **Memory.** Follow the entire process tree through tray residency, first open, hide, and restore.
- **History.** Verify rows and model charts. Measure initial import, restart, and repeated filters separately.

<!-- github-only -->
[Conditions and commands](../benchmarks/0.1.0/README.md) · [Desktop tests](../tools/benchmark/README.en.md) · [History APIs](../tools/benchmark/history/README.en.md)
<!-- /github-only -->
