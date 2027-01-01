[← User guide](README.en.md) · [简体中文](PERFORMANCE.md)

# Relayouter 0.1.0 and Magpie benchmarks

With 10,000 requests, the Usage count first matched its final appearance in **0.60–0.65 seconds** across the three Relayouter runs and 1.25–1.59 seconds in default Magpie. Relayouter averaged about **42% less private working set** over a full tray, open, hide, and restore cycle.

We tested the clean Relayouter 0.1.0 release candidate `e7e0ad6` and the official Magpie v0.1.8124 build on the same Windows x64 PC on January 1, 2027. Both used the same gateway version with GPU rendering enabled. Tables show three-round medians except for repeated queries.

## Time to visible content

| Launch or click to screen match (ms) | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Launch to first Usage count, 10,000 rows | **631.1** | 1,367.4 | 1,334.4 |
| Count at final position, 10,000 rows | 746.0 | 1,367.4 | 1,334.4 |
| Click to Requests page, 10,000 rows | **33.0** | 228.0 | 303.3 |
| Launch to first Usage count, 100,000 rows | **1,048.1** | 1,296.0 | 1,332.4 |
| Count at final position, 100,000 rows | 2,205.2 | **1,296.0** | 1,332.4 |
| Tray click as soon as the gateway was ready | **325.2** | 804.7 | 786.3 |
| Tray click after 75 seconds | 187.5 | 250.5 | 731.2 |
| Restore after 70 seconds hidden | 23.8 | 38.9 | 676.1 |

**A window can respond while its content is loading.** After 75 seconds in the tray, default Magpie replied to a system message in 7.3 ms and Relayouter in 23.9 ms. The page appeared about 63 ms sooner in Relayouter. Tray tests use 10,000 records and each app’s default page. A restored window can briefly show the previous frame. Direct launches open Usage in both apps.

During the 100,000-row import, Relayouter previewed today's count before the progress row disappeared and the count moved up. The observer checks both positions in both apps and requires two consecutive matching frames. The Requests test compares each app’s first screen. Relayouter shows individual rows while Magpie shows statistics and trends. Pixel matches cannot establish data completeness or interactivity. One 100,000-row tab switch had no valid result. The archive keeps the original and repeat groups separate.

## Memory and CPU across a window cycle

| Process tree metric, 10,000 rows | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Mean private working set (MiB) | **51.9** | 88.9 | 87.7 |
| Private working set after 70 s hidden (MiB) | 45.9 | 56.6 | **31.7** |
| Total CPU time (seconds) | **2.62** | 6.62 | 10.58 |

Each run spent 75 seconds in the tray, 10 seconds open, 70 seconds hidden, and 5 seconds reopened. The time-weighted memory average includes WebView2 and index workers. Magpie lightweight used the least memory after 70 seconds hidden. The test does not cover hours of idle time.

## Searching 100,000 requests

| Request list and model chart API time (ms) | Relayouter | Magpie |
| --- | ---: | ---: |
| First read after restart with existing index | **84.13** | 174.69 |
| First jump to page 801 after indexing | **1.86** | 259.79 |
| First filter for requests with a failed attempt | **36.16** | 216.41 |
| Repeated six-step sequence after warmup | **1.78** | 48.89 |
| First page and chart in a fresh profile | 1,874.90 | **595.47** |

Relayouter builds a SQLite index on first import and reuses it for paging and filtering. The tests check matching records, totals, and trends by model. Magpie also generates rankings. The warm median covers 30 passes that reuse cached filters. Timing ends at API return, before drawing.

<!-- github-only -->
[Raw results, repeat run, and commands](../benchmarks/0.1.0/README.md) · [Desktop methodology](../tools/benchmark/README.en.md) · [History APIs](../tools/benchmark/history/README.en.md)
<!-- /github-only -->
