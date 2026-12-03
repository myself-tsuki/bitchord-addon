# Landing pages: BitChord and Melo

Concept: a shop sign for your music. The brand name (MUZO, then BITCHORD or MELO) fills the screen edge to edge in heavy condensed capitals, cropped by the bottom edge. One hard-bordered card sits on top with the only job on the page: paste a Muzo key, copy the add-on URL. When the key is valid, the wordmark letters drop out and READY drops in.

Port of the redesign skill's Wordmark Newsletter Signup into plain HTML/CSS/JS, because both pages are embedded in the Go binary with no build step.

## Colour (semantic tokens)
BitChord, Apple Music pink, light:
- --ground #ffe1e7 (field)   --mark #fa2d48 (wordmark, Apple Music red-pink)
- --paper #ffffff (card)     --ink #1d0a10 (text, borders; 18:1 on paper)
- --accent #d1123a (button, focus; white on it 5.4:1)  --on-accent #ffffff
- --muted #5c3a43 (secondary text, 9:1 on paper)  --danger #b00020 + icon
Melo, mint green on black, dark:
- --ground #050b08  --mark #1e6b45  --paper #0b1510  --ink #e9f5ee (15:1)
- --accent #8fe3bc (button, focus; #04140b on it 12:1)  --muted #a9c2b5 (9:1)  --danger #ff9a9a

## Type
- Display (wordmark only): heavy condensed system stack, SVG text scaled to width.
- Text: system UI stack. Scale 12 / 14 / 16 / 18 / 22 / clamp(28px, 2vw+20px, 40px) headline.
- Mono for the key and the URL. Caps labels at +0.08em only on short field labels.

## Space, radius, elevation
4 px base: 4 8 12 16 24 32 48 64. Radius 0 everywhere (hard sign edges). Elevation is a 3 px ink border, never a shadow.

## Motion
Letter drop on valid key (300 ms out, 560 ms in, staggered), button fill wipe on hover, 160 ms state colours. No continuous animation. Reduced motion: swap the word without movement.

## Not doing
No glow, scanlines, grid backgrounds or gradients; no rounded cards with soft shadows; no 01/02/03 badges on every block.
