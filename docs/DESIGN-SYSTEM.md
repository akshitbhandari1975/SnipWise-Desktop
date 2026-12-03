# SnipWise desktop design system

The React preview lives in `apps/agent-ui/`. Shared neutral and type colors live in
`packages/design-system/tokens.css`; the future cloud console can use those tokens
without sharing the desktop layout. This direction reflects the owner's October 2026
screenshots and feedback.

## Surfaces

The dashboard uses a near-white canvas in light mode and neutral near-black
(`#0d0e10`) in dark mode. Sidebar and detail panels use adjacent charcoal
surfaces, with no purple cast. Dashboard cards use one compact geometry with a
quiet 1px edge and soft hover lift. Their main surfaces stay neutral; text,
code, links, colors, and images appear as small accents and faint preview tints.
The actual color snip swatch remains accurate to its captured color.

The floating dock is intentionally lighter than the dashboard. It starts at
the bottom, can snap to the top or bottom, or can be dragged from its header.
Its icon actions and filter button have no resting border. Search is a single
soft surface with a subtle focus ring; compact cards use neutral surfaces and
only a faint type tint inside the preview. Header, search, filters, carousel,
and footer keep aligned horizontal gutters. The browser preview toggles it
with `Ctrl+Shift+V`; the Go agent owns the eventual global hotkey.

## Type and icons

Bricolage Grotesque sets the SnipWise wordmark, headings, cards, controls,
navigation, and body copy. The clipboard mark is a transparent vector traced
from the owner's reference image. The same asset is masked with theme ink,
so it stays crisp and legible in both light and dark modes. Instrument Serif
is reserved pending a brand review.
The dashboard headline uses up to 58px type at weight 740 and 1 line height.
Descriptions use regular weight at 16px. Sidebar action links use a
15px scale, while folder names use a 19px scale. Dock type scales
down for its compact desktop window. Code and color values
use a monospace face. Both fonts are bundled locally and work offline. Tailwind
CSS v4 is available globally through the Vite plugin, alongside component
styles. Icons come from Lucide and should clarify actions or snip types. Full-color
source marks from the Iconify Logos collection and the Google Docs Simple Icon
are bundled at build time, so source badges never request remote favicons. The
preview names concrete source apps to avoid showing a real app logo beside an
ambiguous source name. Native source attribution still needs capture metadata.

## Interaction

Clicking a card opens or updates the detail panel. With no selection the panel
is absent and the library takes its space. At narrower desktop widths the panel
becomes an overlay so selection still works. The panel offers copy,
conversion, pin, favorite, folder assignment, and add/remove labels. Search includes
labels. Source and folder choices use matching in-app menus with arrow-key,
Enter, Escape, and outside-click behavior instead of native OS dropdowns.
The sidebar has a visible New folder action that opens a focused creation dialog,
accepts clip drag and drop, and
resizes by dragging its edge or using arrow keys on the resize handle. Its
scrollbar is visually hidden while scrolling remains available. Conversion lists
and results use a thin, theme-aware scrollbar without arrow buttons.
The main dashboard scrolls independently with Lenis, while reduced-motion
users get native scrolling. The preview uses sample data in memory; native
capture, persistent folders and labels, and OS paste still require the Go
agent and local store. The native post-save notification policy sends a
content-free OS notification for each guarded, committed capture while both
app windows are hidden. It cannot fire until the watcher, store, and tray are
wired in Phase 1.

QR conversion renders a local PNG preview with copy and download actions. It has no
backend dependency.

## References

- [Pastel Brutalism design reference](https://chrislemke.github.io/website_designs/designs/Pastel_Brutalism.html): one card structure with type color variants, firm outlines, and zero-blur offset shadows.
- [WAI-ARIA select-only combobox example](https://www.w3.org/WAI/ARIA/apg/patterns/combobox/examples/combobox-select-only/): keyboard and focus behavior for the styled selection menus.
- [Iconify Logos](https://icon-sets.iconify.design/logos/): full-color source marks selected at build time.
- [Simple Icons](https://github.com/simple-icons/simple-icons): the bundled Google Docs mark.
