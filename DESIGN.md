# Landing pages: BitChord and Melo

Concept: **a master tape box.** Each page is the printed carton a studio master arrives in. The carton fills the first viewport, its spine carries the name, and a pasted-on spec label is the working form: the listener's Muzo key goes in as the reel's TITLE, the add-on URL comes out as the SOURCE line they copy. A red grease-pencil MASTER / DO NOT COPY stamp presses onto the label when the key reads as a Muzo key, so the page says "this is yours alone" in its own material instead of a warning sentence.

Both pages are one system in two liveries. They are plain HTML/CSS/JS, embedded into the Go binary with `go:embed`, no build step and no external requests.

Replaces the earlier wordmark-sign direction (heavy condensed name across the field, pink/mint). That look is retired; do not reintroduce it.

## Colour (semantic tokens)

One committed carton colour owns each page; the label is the only light surface, and the accent appears on the spine name, the step numbers and the selection.

BitChord — cobalt board:
- `--carton` #15338f, `--carton-deep` #0d2366, `--carton-edge` #091845
- `--on-carton` #eef1fb (12.9:1 on the carton), `--on-carton-dim` #b9c4e8 (7.4:1)
- `--label` #f2f0e6, `--label-cell` #e7e4d6, `--label-rule` #c3c0b1
- `--ink` #16170f (16.8:1 on the label), `--ink-dim` #55564a (7.2:1)
- `--leader` #e8a33d (accent, 7.6:1 on the carton), `--stamp` #c01622, `--ok` #1c5c38

Melo — magnetic-oxide board:
- `--carton` #4a2c17, `--carton-deep` #35200f, `--carton-edge` #1f1208
- `--on-carton` #f6efe6 (11.2:1), `--on-carton-dim` #d4bda6 (7.3:1)
- `--label` #f4f1e8, `--label-cell` #e8e4d7, `--label-rule` #c5c0ae
- `--ink` #15170f, `--ink-dim` #52564a
- `--leader` #3fae71 (accent), `--stamp` #b3121f, `--ok` #1c5c38

LastWave — deep-teal board (colours from the LastWave logo, lastwave.app):
- `--carton` #012226, `--carton-deep` #01191c, `--carton-edge` #000f11
- `--on-carton` #eef6f2, `--on-carton-dim` #a9c3bf
- `--label` #f3f5ec, `--label-cell` #e6eadb, `--label-rule` #c2c7b6
- `--ink` #0d1a17, `--ink-dim` #4c5a55
- `--leader` #c6f100 (LastWave lime; also the copy-button text on the teal), `--stamp` #b3121f, `--ok` #1c5c38
- The LastWave logo (lime disc, four teal bars) is inlined as the spine mark and as a data-URI favicon.

Every text pair is at least 4.5:1, placeholders included (#5d5f52 / #5b5f52 on the label).

## Type

- One family: **Archivo** (SIL OFL 1.1), self-hosted, two WOFF2 subsets in `web/fonts/`, served by the binary from `assets/fonts/` with a one-year immutable cache and `Access-Control-Allow-Origin` (fonts load in CORS mode even same-origin). Weights 400 and 700 from one variable file; `font-display: swap` with a Helvetica fallback close in metrics.
- Mono (`ui-monospace` stack) only where the text is real data: the key, the add-on URL, the quota numbers. Never as decoration.
- Scale: 12.5 (printed cell captions, caps +0.14em) / 14 / 16 body / 17 running text / 19 / clamp 20–26 / clamp 34–56 title / clamp 42–88 spine.
- Headline 0.96 line-height at -0.03em; body 1.55–1.6 at tracking 0, measure under 68ch.

## Space, radius, elevation

4 px base: 4 8 12 16 24 32 48 72. Radius 0 everywhere except the circular stamp — a printed carton has square corners. Elevation is printed rules and one soft shadow where the label sits on the board; no shadows anywhere else, no hard offset blocks.

## Layout

Desktop: the carton is a two-column grid, a 15rem spine (name set vertically, reel mark above, master line below) beside the face, where the headline, lede, printed spec strip and the label stack. The label is capped at 40rem. Phone (under 60rem): one column, the spine turns horizontal at the top edge, the label fills the width, the stamp shrinks and tucks to its corner.

The facts sit in a printed spec strip (FORMAT / FALLBACK / PER SEARCH / PER PLAY) divided by rules, not in cards. The steps are a numbered track list on the carton's back panel.

## Motion

One authored moment: the stamp presses on when the key becomes valid (220 ms, opacity with scale 1.15 → 1, `cubic-bezier(0.16, 0.84, 0.28, 1)`). Everything else is a 160 ms colour change on hover and a 320 ms quota-gauge fill. No continuous animation, no entrance animation, no hover lift. Under `prefers-reduced-motion: reduce` the stamp appears without movement and the transitions are off; all content is visible at rest.

## Not doing

No centred hero with two buttons, no feature cards, no icon tiles, no stat strip, no FAQ. No tracked all-caps eyebrow above the headline. No gradient text, no glass, no neon on near-black, no decorative mono. No system face as the display voice. No 01/02/03 except on the track list, where the steps really are ordered.
