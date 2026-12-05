# Transitloom brand

All brand decisions live here. Colors and fonts in code are the tokens at the top of `src/styles.css`; the mark is `src/Logo.tsx`, and `public/favicon.svg` is its small form, without the stop.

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

One idea: a shuttle weaving. A thread runs down the page and crosses it between sections, its shuttle turning into a bus, a metro, a tram, a ferry and a cable car on the way across; the data path untangles into lines as the page scrolls, or at a click on a step, and a chosen trip is woven over the cloth. All of it is on the public site only. Text never waits for an animation, the page is held only for the data path's short scroll, and with reduced motion the page is complete and still. The panel moves only to show that something happened.

## Voice

- Say plainly what to do, then why.
- Promise only what the product does: no invented numbers, customers or percentages.
- An error says what is wrong and how to fix it.
- A stop code is never merged into a stop name.
- The site opens on two paths, the cloud and your own server, and the docs are one page beside it.
- Turkish is the source language. English follows it in `src/i18n.en.ts`; a test fails when a text has no translation.
