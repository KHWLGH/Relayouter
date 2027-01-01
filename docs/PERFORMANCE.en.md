[← User guide](README.en.md) · [简体中文](PERFORMANCE.md)

# Relayouter 0.1.0 and Magpie benchmarks

With 10,000 simulated requests, Relayouter showed today’s request count about 736 ms earlier than Magpie’s default mode, a **53.8% shorter wait**. Across three launches on the same PC, the median time from launch to the first visible count was 0.63 seconds for Relayouter and 1.37 seconds for Magpie.

Over a full cycle in the tray, with the window open, hidden, and restored, Relayouter used **41.7% less memory** on average and **60.4% less CPU time** than default Magpie. With 100,000 records indexed, Relayouter’s history API took **91.9% less time** than Magpie’s to filter by provider and model.

Percentages compare unrounded medians against the indicated Magpie mode. ↓ means Relayouter took less time or used fewer resources. ↑ means it took longer or used more.

## Usage and Requests

Both apps opened directly to Usage. Across the three runs with 10,000 records, the count appeared in 0.60–0.65 seconds in Relayouter and 1.25–1.59 seconds in default Magpie.

| Time to visible content (ms) | Relayouter | Magpie default | Magpie lightweight | vs. default | vs. lightweight |
| --- | ---: | ---: | ---: | ---: | ---: |
| First visible count, 10,000 records | 631.1 | 1,367.4 | 1,334.4 | ↓ 53.8% | ↓ 52.7% |
| Count in final position, 10,000 records | 746.0 | 1,367.4 | 1,334.4 | ↓ 45.4% | ↓ 44.1% |
| Click to first view of Requests, 10,000 records | 33.0 | 228.0 | 303.3 | ↓ 85.5% | ↓ 89.1% |
| First visible count, 100,000 records | 1,048.1 | 1,296.0 | 1,332.4 | ↓ 19.1% | ↓ 21.3% |
| Count in final position, 100,000 records | 2,205.2 | 1,296.0 | 1,332.4 | ↑ 70.2% | ↑ 65.5% |

After a click on Requests, the first screen appeared about 195 ms earlier in Relayouter than in default Magpie, an **85.5%** shorter wait. Relayouter showed individual requests, while Magpie showed totals and trends.

With 100,000 records, Relayouter displayed a preview while building the index. The count moved up when the progress bar disappeared. Compared with default Magpie, the count first appeared about 248 ms earlier and reached its final position about 909 ms later.

## Opening and restoring the main window from the tray

When we clicked the tray icon as soon as the gateway was ready, Relayouter displayed the main window’s content about 479 ms earlier than default Magpie, a **59.6%** shorter wait. A left click opened each app’s default page, Usage in Relayouter and Agents in Magpie.

| Tray action (ms, 10,000 records) | Relayouter | Magpie default | Magpie lightweight | vs. default | vs. lightweight |
| --- | ---: | ---: | ---: | ---: | ---: |
| Open as soon as the gateway is ready | 325.2 | 804.7 | 786.3 | ↓ 59.6% | ↓ 58.6% |
| Open after 75 seconds in the tray | 187.5 | 250.5 | 731.2 | ↓ 25.2% | ↓ 74.4% |
| Restore after 70 seconds hidden | 23.8 | 38.9 | 676.1 | ↓ 38.9% | ↓ 96.5% |

After 75 seconds in the tray, default Magpie responded to a system message sooner (7.3 ms versus 23.9 ms for Relayouter). Relayouter displayed the page about 63 ms earlier. A restored window may initially show its previous frame.

## Memory and CPU use

Before opening the main window for the first time, Relayouter used 27.4 MiB in the tray, **60.4% less** than default Magpie. After the window had been open and then hidden for 70 seconds, Relayouter still used 10.7 MiB less than default Magpie. Magpie’s lightweight mode used the least memory at that point.

| Process tree (10,000 records) | Relayouter | Magpie default | Magpie lightweight | vs. default | vs. lightweight |
| --- | ---: | ---: | ---: | ---: | ---: |
| Average memory over the full cycle (MiB) | 51.9 | 88.9 | 87.7 | ↓ 41.7% | ↓ 40.8% |
| Memory after 75 seconds in the tray (MiB) | 27.4 | 69.3 | 31.1 | ↓ 60.4% | ↓ 11.6% |
| Memory after 10 seconds open (MiB) | 116.9 | 129.7 | 192.5 | ↓ 9.9% | ↓ 39.3% |
| Memory after 70 seconds hidden (MiB) | 45.9 | 56.6 | 31.7 | ↓ 18.9% | ↑ 44.7% |
| Memory 5 seconds after restore (MiB) | 101.5 | 122.2 | 183.3 | ↓ 16.9% | ↓ 44.7% |
| Total CPU time (s) | 2.625 | 6.625 | 10.578 | ↓ 60.4% | ↓ 75.2% |

Memory figures cover the private working set of the entire process tree, including WebView2 and indexing subprocesses. Each phase uses the median of its last five samples. The full-cycle average weights samples by elapsed time. CPU time runs from process launch through the last sample after restore.

## Indexing and paging through request history

On the first import of 100,000 records, Relayouter built a SQLite index and took about 1.28 seconds longer than Magpie to return the first page and chart. After a restart, Relayouter reused the index and took **51.8% less time** to return the first page. The first query for page 801 took 1.86 ms in Relayouter versus 259.79 ms in Magpie, a **99.3%** reduction.

| History API time (ms) | Relayouter | Magpie | vs. Magpie |
| --- | ---: | ---: | ---: |
| First page after restart | 84.13 | 174.69 | ↓ 51.8% |
| First query for page 801 | 1.86 | 259.79 | ↓ 99.3% |
| First filter by provider | 20.28 | 235.35 | ↓ 91.4% |
| First filter by provider and model | 16.11 | 197.85 | ↓ 91.9% |
| First filter for requests with a failed attempt | 36.16 | 216.41 | ↓ 83.3% |
| First query for page 41 with provider and model filters | 1.63 | 68.86 | ↓ 97.6% |
| Six queries after warm-up | 1.78 | 48.89 | ↓ 96.4% |
| First page with an empty cache, including setup | 1,874.90 | 595.47 | ↑ 214.9% |
| Six queries with an empty cache, including setup | 1,963.76 | 1,589.81 | ↑ 23.5% |

Each page contains 100 records. Each sequence loaded pages 1 and 801, then ran three filters (provider, provider and model, and failed attempts). The last query loaded page 41 for the selected provider and model. The warm result is the median of 30 sequences with caching enabled.

Both APIs returned the same records, totals, and trends by model. Magpie also generated rankings. Timing ended when the APIs returned, before rendering.

## Test conditions

- January 1, 2027, Windows x64, Intel Core Ultra 9 285H, Intel Arc 140T. The Relayouter 0.1.0 release candidate and the official Magpie v0.1.8124 build used the same gateway version with GPU rendering enabled. Results are medians of three runs in rotating order, except for the repeated queries.
- Each launch used a fresh portable directory. All requests were unpriced, so Relayouter’s daily request count equaled Magpie’s daily unpriced count. The daily totals covered all 10,000 records in the smaller test and 57,601 of the 100,000 in the larger test.
- The observer timed the first of two consecutive frames matching the reference image. The count could appear in either the preview or the final position. The tests did not measure time to interactivity.
- One switch to Requests with 100,000 records had no valid reading. The table uses the original group’s startup times. The archive keeps the repeat runs separate.

[Raw results, repeat run, and commands](../benchmarks/0.1.0/README.md) · [Desktop methodology](../tools/benchmark/README.en.md) · [History APIs](../tools/benchmark/history/README.en.md)
