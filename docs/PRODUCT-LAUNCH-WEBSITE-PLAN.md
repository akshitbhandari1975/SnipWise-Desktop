# SnipWise — Product Launch Website & Marketing Plan

> **Document Type:** Product Management & Marketing Launch Specification  
> **Target Audience:** Potential Users (Developers, Designers, Writers, Power Users) & AI Agent / Front-end Engineers (Claude)  
> **Design References & Inspo:** [Photsy.app](https://www.photsy.app/) · [Supaste.com](https://www.supaste.com) · [Piixpal](https://piixpal.dvkk.dev)  
> **Status:** v1.0 Launch Planning  

---

## 1. Executive Summary: What is SnipWise?

**SnipWise** is a lightweight, local-first clipboard operating system and desktop companion for Windows and macOS. It replaces the ephemeral and unorganized native clipboard (`Win+V`) with a blazing-fast, secure, and customizable workspace that captures, organizes, converts, and expands whatever you copy.

### The Elevator Pitch
> *"Your clipboard is your active working memory. Stop letting Windows forget it after 25 clips or a reboot, and never trust a cloud server with your passwords. SnipWise keeps your clipboard instant, private, offline-first, and armed with 31 converters and inline shortcuts — with zero memory bloat and an optional pixel companion."*

### The Core Pillars
1. **Blazing Fast & Ultra-Lightweight:** Written in pure Go with an embedded native webview. Instant popup under 100ms, using under 30MB of RAM (unlike Electron apps eating 200MB+).
2. **Radical Privacy & Security by Architecture:**
   - **Sensitive Guard:** Automatically detects password managers (1Password, Bitwarden, KeePassXC) and skips them.
   - **Zero-Network Hotkey Path:** 100% offline-first. Your clips never touch our servers.
   - **True E2EE Sync:** Syncs directly device-to-storage into the user's **own Google Drive** (`appDataFolder`) using XChaCha20-Poly1305 encryption and Ed25519 signing with a 24-word recovery phrase.
3. **Power Tools Built-In:**
   - **31 Instant Converters:** Markdown↔HTML, JSON↔YAML↔CSV, Base64, Case transformations, QR generation, Color Hex↔RGB↔HSL.
   - **Inline Text Shortcuts:** Type `;trigger` and hit Space anywhere to instantly expand text, code, or images.
   - **Native Drag-and-Drop (OLE):** Drag clips directly into Discord, Slack, Photoshop, VS Code, or Explorer.
4. **Delight & Personality (The Pixel Pal):** A draggable retro pixel desktop companion that sits on your taskbar, hangs from your windows, reacts with cute emotes when you copy, and gives content-free notifications.

---

## 2. Day-to-Day Real-Life Use Cases (Relatable Scenarios)

The landing page must not simply list dry features; it must showcase **concrete friction points** people experience daily and how SnipWise makes them disappear.

### Use Case 1: The Software Engineer / DevOps ("Zero Context-Switching")
* **The Daily Pain:** You're debugging an API. You copy a curl command, then a bearer token, then an error stack trace, then an endpoint URL. Native Windows clipboard forgets your earlier snippet, and you accidentally paste a sensitive API key into a Slack channel or lose your formatted JSON.
* **The SnipWise Solution:**
  - Press `Win+V` (or custom chord) to access infinite, searchable, auto-categorized history.
  - 1-click **Beautify JSON** or convert **JSON to YAML** directly inside the quick dock without visiting sketchy formatting websites.
  - Type `;sh-deploy` in terminal and watch it expand your complex Docker command.
  - `Sensitive` guard ensures your 1Password vault items are never stored in history.

### Use Case 2: The UI/UX Designer & Creative ("Color Harmony & Asset Pipeline")
* **The Daily Pain:** You take 5 quick screenshots of UI inspiration, copy hex codes from Figma, and download icon links. Your desktop becomes a cluttered graveyard of `Screenshot_2026...png` files.
* **The SnipWise Solution:**
  - Every screenshot is automatically stored and categorized with a visual preview.
  - Drag an image card directly out of the SnipWise dock straight onto your Figma canvas or Photoshop layer (no file saving required!).
  - Copy `#B69CFF` and immediately see its RGB, HSL, and complementary/analogous color harmonies.
  - Pin client brand colors to the top or drop them into a nested "Brand Assets" folder.

### Use Case 3: The Content Creator, Writer & Marketer ("Instant Re-use & Formatting")
* **The Daily Pain:** You write outreach emails, support answers, or documentation. You constantly re-type the same links, meeting booking URLs, and formatted templates, or you copy Markdown and struggle to paste it cleanly as HTML.
* **The SnipWise Solution:**
  - Set up inline shortcuts like `;cal` to paste your Calendly link, or `;intro` to insert an entire personalized greeting.
  - 1-click convert Markdown to clean HTML or HTML back to Markdown.
  - Organize research into nested folders: *Client A > Content Ideas*.

### Use Case 4: The Privacy-Conscious Professional ("Total Data Sovereignty")
* **The Daily Pain:** Clipboard history contains private chats, customer emails, internal documents, and credentials. Most cloud clipboard apps upload this data in plaintext to unknown AWS servers.
* **The SnipWise Solution:**
  - SnipWise operates 100% offline.
  - If cloud sync is turned on, ops are encrypted on-device before leaving your laptop.
  - Data syncs directly to your own personal Google Drive. The SnipWise servers *cannot* read your clips even if subpoenaed.

---

## 3. Video Recording Specifications & Shot List

To make the landing page feel alive (like **Photsy**, **Supaste**, and **Piixpal**), you will record 5–6 short, looping screencasts (MP4 / WebM / GIF). 

### Recording Setup Checklist:
- **Resolution:** 1920 × 1080 (or 2560 × 1440 scaled 125% DPI for crisp text).
- **Framerate:** 60 FPS (smooth motion).
- **Theme:** Clean Dark Mode (near-black charcoal `#111215`) or high-contrast Light Mode.
- **Desktop:** Clean background (minimal gradient or solid abstract wallpaper, no desktop icons visible).
- **Cursor:** Subtle click ripple/highlight enabled in recording software (OBS or Screen Studio).
- **Clip Duration:** 5 to 10 seconds each, trimmed to loop seamlessly.

### Shot-by-Shot Table:

| Video ID | Title | What to Show (Step-by-Step Script) | Target Duration | Placement on Website |
|---|---|---|---|---|
| **VID-01** | **Hero: Quick Dock in Action** | 1. Highlight code in VS Code & press `Ctrl+C`.<br>2. Press `Win+V` to summon the sleek floating Quick Dock.<br>3. Arrow down to select a previous snippet.<br>4. Hit `Enter` to paste it instantly into the active window. | 6–8 seconds | **Hero Section** (Inside floating desktop mockup frame) |
| **VID-02** | **Native Drag-and-Drop** | 1. Open SnipWise dock beside Discord or Figma.<br>2. Click and hold an image snip or code card.<br>3. Drag it out with the green copy indicator.<br>4. Drop it directly into Discord chat / Figma canvas. | 5–7 seconds | **Interactive Feature 1: Drag-Out Magic** |
| **VID-03** | **Inline Shortcut Expansion** | 1. Open an editor (VS Code, Notion, or browser textbox).<br>2. Type `;meet` or `;sql-user` followed by `Space`.<br>3. The trigger text instantly vanishes and expands into the full multi-line snippet. | 5–6 seconds | **Interactive Feature 2: Inline Shortcuts** |
| **VID-04** | **1-Click 31 Converters** | 1. Select a JSON clip in the Quick Dock.<br>2. Click `Convert` icon → choose `JSON to YAML`.<br>3. Watch the preview instantly render clean YAML and copy to clipboard in 1 click.<br>4. Show quick QR code generation from a URL. | 8–10 seconds | **Interactive Feature 3: Transform Anything** |
| **VID-05** | **The Draggable Pixel Pal** | 1. Show the pixel pal resting at the bottom corner of the desktop.<br>2. Copy some text — pal pops a sparkle emote (`✨`) and subtle reaction.<br>3. Click and drag the pal to the top bar where it hangs on a cute string. | 6–8 seconds | **Interactive Feature 4: Meet Your Companion** |
| **VID-06** | **Nested Folders & Dashboard** | 1. Open Dashboard (`Ctrl+Shift+D`).<br>2. Show smooth masonry grid of clips (code, images, colors, links).<br>3. Drag clips into nested folders (*Work > API*).<br>4. Filter by type (Color badge / Image badge). | 8–10 seconds | **Use Case Section / Dashboard Showcase** |

---

## 4. Feature Differentiation Table (SnipWise vs The Market)

This table should be prominently featured on the website to immediately demonstrate superiority over native tools and paid competitors.

| Feature / Metric | **SnipWise** | **Windows Built-in (`Win+V`)** | **Supaste** | **Maccy / Paste (Mac)** | **Raycast / Cloud Managers** |
|---|:---:|:---:|:---:|:---:|:---:|
| **Memory Footprint (RAM)** | **< 30 MB** (Pure Go) | System daemon (~15MB) | ~120–200 MB (Electron) | 80–250 MB | 250 MB+ |
| **Startup / Popup Latency** | **< 100 ms (Instant)** | ~150–300 ms | ~150–250 ms | Instant (Mac only) | ~150 ms |
| **Storage & History Limit** | **Unlimited local SQLite** | 25 items only (cleared on reboot) | Unlimited | Unlimited | Tier-limited or Cloud |
| **31 Built-in Converters** | **✅ Yes (JSON, YAML, QR, MD, Base64, Colors)** | ❌ No | ❌ Limited | ❌ No | ⚠️ Via extensions |
| **Inline Shortcuts (`;alias`)** | **✅ Yes (Text, Code, Images)** | ❌ No | ✅ Yes (Text only) | ❌ No | ⚠️ Snippet expansion |
| **Native Drag & Drop to Apps** | **✅ Yes (OLE into any app)** | ❌ No | ✅ Yes | ⚠️ Partial | ❌ No |
| **Password Manager Protection** | **✅ Yes (`Sensitive` Guard)** | ⚠️ Unreliable | ⚠️ Partial | ⚠️ Partial | ❌ Often captures |
| **Cloud Sync Security** | **100% E2EE (XChaCha20-Poly1305)** | Microsoft Account (Cloud plain) | Proprietary Cloud | iCloud / Cloud | Proprietary AWS / Cloud |
| **Cloud Storage Ownership** | **Your own Google Drive ($0 cost)** | Microsoft servers | Locked to vendor | Apple iCloud | Vendor DB |
| **Works 100% Offline** | **✅ Always (Zero network calls)** | ✅ Yes | ⚠️ Needs auth | ✅ Maccy / ⚠️ Paste | ❌ Partial |
| **Desktop Pixel Companion** | **✅ Yes (Draggable Pal with emotes)** | ❌ No | ❌ No | ❌ No | ❌ No |
| **Price / License** | **Free & Open Source Core** | Free (Built-in) | $39+ Paid | $14.99/yr or Subscription | $8–$16/mo Subscription |

---

## 5. Website Architecture & Section-by-Section Wireframe

The design will adopt the aesthetic excellence of **Photsy** (modern glassmorphism, floating windows, subtle glowing gradients) combined with the workflow clarity of **Supaste** and the delightful retro/minimal community vibe of **Piixpal**.

### Theme & Palette:
- **Background:** Deep dark charcoal `#0C0D0E` with faint mesh radial gradients (`#7C3AED` purple glow, `#3B82F6` blue accent).
- **Cards & Surfaces:** `#16181B` with subtle 1px border `#272A30` and faint backdrop-blur.
- **Typography:** Modern grotesque (`Bricolage Grotesque` or `Inter` + `JetBrains Mono` for code).
- **Accents:** 5 Snip Type Tokens:
  - Text: Slate / Neutral `#94A3B8`
  - Code: Emerald `#10B981`
  - Link: Sky `#0EA5E9`
  - Color: Purple `#A855F7`
  - Image: Amber `#F59E0B`

---

### Detailed Section Breakdown

```
┌────────────────────────────────────────────────────────────────────────┐
│ [1] STICKY HEADER                                                      │
│  Logo [SnipWise] · Features · Use Cases · Specs · Sponsor · [Download] │
├────────────────────────────────────────────────────────────────────────┤
│ [2] HERO SECTION                                                       │
│  Badge: "v0.1.0 Beta Released · 100% Local-First"                     │
│  Headline: "The Clipboard Operating System for Power Users."           │
│  Subhead: "Catch everything. Convert anything. Zero memory bloat.      │
│            Encrypted into your own Google Drive."                      │
│  CTA: [Download for Windows (x64)] [Star on GitHub]                    │
│                                                                        │
│  ┌──────────────────────────────────────────────────────────────┐      │
│  │  INTERACTIVE FLOATING HERO DOCK                              │      │
│  │  (Playing VID-01 / Interactive Clip Selection Card Demo)     │      │
│  └──────────────────────────────────────────────────────────────┘      │
│  Proof Badges: <30MB RAM · 100% Offline-First · E2EE · No Accounts Req │
├────────────────────────────────────────────────────────────────────────┤
│ [3] DAY-TO-DAY USE CASES (Interactive Tabbed Switcher)                 │
│  [ For Developers ]  [ For Designers ]  [ For Writers ]  [ For All ]   │
│  - Shows split layout: Problem vs Solution + Live Video/Demo           │
├────────────────────────────────────────────────────────────────────────┤
│ [4] INTERACTIVE FEATURE SHOWCASE (Moving Elements & Cards)             │
│  - Card A: Instant Inline Shortcuts (`;alias` expander)                │
│  - Card B: Native Drag-to-App (OLE into Figma/Discord/VSCode)          │
│  - Card C: 31 Built-in Converters (Interactive converter sandbox)     │
│  - Card D: Meet Your Pixel Pal (Interactive mascot you can drag/click) │
├────────────────────────────────────────────────────────────────────────┤
│ [5] HOW IT COMPARES (Differentiation Table)                            │
│  SnipWise vs Windows Win+V vs Supaste vs Raycast vs Paste             │
├────────────────────────────────────────────────────────────────────────┤
│ [6] RADICAL PRIVACY & ARCHITECTURE ("The Engine Room")                 │
│  - Sensitive Guard flow diagram (Auto-detects password managers)       │
│  - Device-to-Google Drive E2EE diagram (Zero server data path)         │
├────────────────────────────────────────────────────────────────────────┤
│ [7] COMMUNITY, SPONSOR & REQUEST A FEATURE (Piixpal-style)             │
│  - Upvote/Submit Feature Requests widget                               │
│  - "Sponsor Developer" / "Buy me a coffee" badge                       │
├────────────────────────────────────────────────────────────────────────┤
│ [8] FOOTER & FAQ                                                       │
│  - FAQs (Is it free? How does sync work? Is my data safe?)             │
│  - Direct links to GitHub, Releases, Documentation, License (MIT)      │
└────────────────────────────────────────────────────────────────────────┘
```

---

## 6. Community Features: Sponsor & Feature Requests (Piixpal Style)

Following the **Piixpal** inspiration:
1. **Interactive "Request a Feature" Widget:**
   - Embed a lightweight modal or feedback board (via GitHub Discussions API, Neon table, or Supabase).
   - Allows users to type what they want (e.g. "Mac version", "Global regex search", "Vim keybindings") and vote on existing roadmap items.
   - Shows live status badges: `Under Consideration`, `In Progress`, `Shipped`.
2. **"Sponsor & Support" Component:**
   - A friendly card: *"SnipWise is 100% free, local-first, and respects your privacy with zero VC funding. If it saves you time every day, consider supporting continuous development!"*
   - Buttons: **GitHub Sponsors**, **Buy Me A Coffee**, **Ko-fi**.

---

## 7. Master Claude Prompt (Copy & Paste to Claude)

The prompt below is formatted and ready to be given directly to Claude (or any web development agent) along with this specification file to generate the website code.

```markdown
### SYSTEM ROLE
You are an elite Senior Full-Stack Designer and Frontend Engineer specializing in high-converting SaaS landing pages with rich aesthetics (inspired by photsy.app, supaste.com, and piixpal.dvkk.dev).

### OBJECTIVE
Build the official product launch website for **SnipWise** (a local-first, private clipboard manager for Windows/macOS with 31 converters, inline text shortcuts, native drag-and-drop, E2EE Google Drive sync, and a pixel companion).

### INPUT SPECIFICATION
Please thoroughly read the complete product architecture, use cases, differentiation table, and section wireframes documented in `docs/PRODUCT-LAUNCH-WEBSITE-PLAN.md`.

### KEY REQUIREMENTS
1. **Aesthetics & Motion:**
   - Modern dark mode palette with charcoal background (`#0C0D0E`), subtle glowing ambient gradients, and crisp 1px borders.
   - Smooth micro-interactions, hover lifts, and clean tab transitions.
   - Floating interactive Quick Dock component mimicking the real desktop app.
   - Draggable / interactive Pixel Pal widget (like Piixpal).
2. **Sections to Build:**
   - **Sticky Navigation:** Logo with brand mark, Nav links, GitHub Star count button, and "Download for Windows" CTA.
   - **Hero Section:** High-converting copy, download button, video player / mockup window, and proof pills (<30MB RAM, 100% Offline-First, E2EE).
   - **Use Case Tabs:** Interactive selector switching between Developers, Designers, Writers, and Power Users with live video loops and bullet points.
   - **Interactive Feature Grid:**
     - 1. Inline Shortcuts (`;alias` expander)
     - 2. Native OLE Drag & Drop
     - 3. 31 Converters Interactive Playground (allow visitor to click and test JSON to YAML or case conversion directly on the site!)
     - 4. Pixel Companion showcase
   - **Differentiation Comparison Matrix:** Clean comparison table highlighting SnipWise vs Win+V, Supaste, Paste, and Raycast.
   - **Privacy Architecture Showcase:** Interactive graphic demonstrating how clips travel encrypted directly to the user's Google Drive with 0 server hops.
   - **Community Section:** Piixpal-style "Request a Feature" form and "Sponsor Project" card.
   - **FAQ & Footer:** Common questions and download links.
3. **Tech Stack:** Next.js (App Router) or React + Vite, Tailwind CSS, Lucide icons, Framer Motion for animations.
```

---
*Created by the SnipWise Product & Architecture Team.*
