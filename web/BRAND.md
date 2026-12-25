# Transitloom brand

Colors and fonts in code are the tokens at the top of `src/styles.css`. The public site and docs share their surface tokens in `src/public.css`. The mark is `src/Logo.tsx`. The favicon uses its small form without the stop. The picture shown with shared links is `public/share.png` (`public/share-tr.png` for Turkish pages), drawn by `share-image.html`.

## Idea

A loom weaves with a shuttle that carries thread from side to side. "Shuttle" is also a transit word, and in Turkish a person who keeps going back and forth "weaves a shuttle" (*mekik dokumak*). Every line is a thread, every stop a knot; the product weaves them into one answer a rider can read.

## Mark

Two threads cross twice, each on top once, and close into a shuttle around a stop. It always sits on its blue tile, beside the name, and is not used below 24 px except as the favicon.

## Color

Named after dyes and cloth. Light and dark values are one token each, so a screen never picks a color for one theme.

| Name | Token | Light | Dark | Use |
|---|---|---|---|---|
| Çivit (indigo) | `--color-primary` | `#2B59E8` | `#8FA9FF` | Actions, selection, start point |
| Aspir (safflower) | `--color-accent` | `#C2410C` | `#FDBA74` | End point, section labels; sparingly |
| Mürekkep (ink) | `--color-foreground` | `#10162B` | `#EEF1F8` | Text |
| Pamuk (cotton) | `--color-background` | `#F6F7FB` | `#0D1220` | Page |
| Dokuma (cloth) | `--color-card` | `#FFFFFF` | `#161C2D` | Cards, panels |
| İplik (thread) | `--color-border` | `#DFE3EC` | `#2A3248` | Lines, the loom's plain threads |

The tile stays `#2B59E8` in both themes. Transit mode colors (`modeColors` in `src/format.ts`) stay the same in both themes, with white text on chips; thin marks are brightened on the dark ground.

## Type

- **Bricolage Grotesque:** the name and headings only.
- **Inter:** everything else, because a data panel must stay legible at small sizes.

Both are bundled, so a page loads no font from a third party.

## Motion

The public site uses transit diagrams to show how a feed becomes a route. The sample network changes with the journey option, and the feed diagram changes when a publishing step is selected. Both can be explored at the reader’s pace. The panel moves only to show that something happened.

## Voice

- Say plainly what to do, then why.
- Promise only what the product does: no invented numbers, customers or percentages.
- An error says what is wrong and how to fix it.
- A stop code is never merged into a stop name.
- The site opens on two paths, installing on your own server and the open-source code, and the docs are one page beside it.
- English is the source language. Turkish translations live in `src/i18n.tr.ts`; a test fails when a text has no translation.
