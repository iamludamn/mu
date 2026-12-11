# Editing latency

Run both clients on the same machine. The frame benchmark drives Mu's note view through MyGo's software renderer on each platform. It includes editing, Markdown layout and drawing. The product benchmark drives the shipping browser client through Chromium's input protocol and reads the saved Markdown files back from a temporary workspace.

Both use a 920 × 740 viewport, 125% document zoom and keyboard sound off. A Latin sample inserts one `x`. A Chinese sample composes `ni`, updates to `nin` and commits `您`. Each case discards five warm-up samples and reports the median and 95th percentile of 22 samples. For continuity with the native probe, the sorted samples use the upper middle observation for p50 and zero-based index `floor(0.95 × (n − 1))` for p95. The browser measurement ends when the application's animation-frame callback returns. Each of its three IME steps waits for its own frame. The display's final presentation and the physical keyboard or IME candidate window are outside these measurements.

## Reproduce

Use Go from `go.mod`, Python 3, Node 22+ and a Chromium executable. The browser driver is a development dependency and can live outside the repository.

```sh
npm install --prefix /tmp/mu-bench-tools playwright-core@1.65.0
export NODE_PATH=/tmp/mu-bench-tools/node_modules
python3 scripts/patch-mygo.py
python3 scripts/bench-web/frames.py native
python3 scripts/bench-web/frames.py web --browser /path/to/chromium
python3 scripts/build-web.py
go build -o bin/mdnote ./cmd/app
node scripts/bench-web/product.cjs ./bin/mdnote /path/to/chromium
```

To measure the pre-migration client, prepare a checkout at `c418742`, run its `scripts/patch-mygo.py` there, then run `python3 scripts/bench-web/frames.py native --repo /path/to/that/checkout` from the new checkout. The driver uses a Go build overlay, so it can exercise the same fixture on both revisions. The product runner supports macOS and Linux, launches a headless Chromium process, and removes its synthetic notes and workspace settings on exit.

## Compare keyboard sound

The `--sound` option measures a 48,934-byte note in a fresh instance. Latin input starts at Chromium's keydown event for `x`. The Chinese sequence and end-of-frame boundary match the product test above. An enabled-sound run checks that the AudioContext resumed and the worklet received nonzero PCM before recording samples. The browser process is muted. An unset preference in Mu selects Off.

```sh
for sound in Off Creamy Creamy Off Creamy Off Off Creamy; do
  node scripts/bench-web/product.cjs ./bin/mdnote /path/to/chromium --sound="$sound" || break
done
```

On the same M5 and Chromium 158, revision `0fb1b44` produced the following milliseconds over four runs per setting, with 88 measured samples per input mode. Each trial verified the saved content and resumed editing after a reload.

| Keyboard sound | Latin p50 / p95 | IME sequence p50 / p95 |
| --- | ---: | ---: |
| Off | 15.9 / 20.0 | 46.6 / 50.9 |
| Creamy | 15.8 / 20.7 | 46.5 / 51.1 |

## Reference run

Measured on 2026-12-11 on one Apple M5 MacBook Pro with Go 1.27.3 and Chromium 158. The native binary was built from `c418742`. The Web client ran in headless Chromium. Numeric cells show milliseconds as **median / p95**.

| Note and edit position | Native Latin | Web Latin | Native IME sequence | Web IME sequence |
| --- | ---: | ---: | ---: | ---: |
| 197 bytes, last paragraph | 0.98 / 1.20 | 2.10 / 3.50 | 5.54 / 6.42 | 6.40 / 6.80 |
| 9,814 bytes, last paragraph | 5.82 / 6.21 | 3.10 / 5.70 | 9.46 / 10.89 | 7.80 / 9.30 |
| 48,934 bytes, last paragraph | 9.74 / 10.59 | 5.20 / 6.50 | 15.27 / 15.74 | 11.30 / 12.50 |
| 48,934 bytes, middle of prose | 7.51 / 9.95 | 9.50 / 10.00 | 15.60 / 15.90 | 26.90 / 29.60 |
| 48,934 bytes, middle of quote | 7.16 / 10.36 | 8.70 / 12.60 | 15.71 / 15.95 | 28.30 / 29.80 |

The production Chromium runner measured these intervals at the end of each note, including the wait for each browser frame. It also verified the exact saved Markdown and resumed editing after a reload.

| Note size | Web Latin | Web IME sequence |
| ---: | ---: | ---: |
| 197 bytes | 15.9 / 17.6 | 44.6 / 47.9 |
| 9,814 bytes | 16.0 / 18.4 | 47.1 / 48.4 |
| 48,934 bytes | 15.8 / 18.6 | 46.1 / 49.6 |
